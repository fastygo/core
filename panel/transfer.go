package panel

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/ports"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

var errCSVImportRollback = errors.New("csv import rollback")

func (p *Panel) collectionUniqueSpecs(ctx context.Context, ds, collection string) []domain.IndexSpec {
	if p.svc == nil {
		return nil
	}
	col, ok := p.datasetCollection(ctx, ds, collection)
	if !ok {
		return nil
	}
	var out []domain.IndexSpec
	seen := map[string]bool{}
	add := func(spec domain.IndexSpec) {
		if !spec.Unique || spec.Collection != collection || len(spec.Fields) == 0 {
			return
		}
		key := strings.Join(spec.Fields, "\x00")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, spec)
	}
	for _, spec := range col.UniqueWithIndexes() {
		add(spec)
	}
	for _, f := range col.Fields {
		if f.Unique {
			add(domain.IndexSpec{Collection: collection, Fields: []string{f.Name}, Unique: true})
		}
	}
	for _, idx := range col.Indexes {
		if idx.Unique {
			add(domain.IndexSpec{Collection: collection, Fields: idx.Fields, Unique: true})
		}
	}
	if p.cfg.IndexLister != nil {
		if specs, err := p.cfg.IndexLister(ctx, ds); err == nil {
			for _, spec := range specs {
				add(spec)
			}
		}
	}
	return out
}

func uniqueTupleKey(spec domain.IndexSpec, data map[string]any) (string, bool) {
	parts := make([]string, len(spec.Fields))
	for i, f := range spec.Fields {
		v, ok := data[f]
		if !ok || v == nil {
			return "", false
		}
		if s, ok := v.(string); ok {
			if mode := spec.Normalize[f]; mode != "" {
				s = domain.NormalizeValue(mode, s)
			}
			parts[i] = "s:" + s
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			parts[i] = fmt.Sprintf("v:%v", v)
		} else {
			parts[i] = "j:" + string(b)
		}
	}
	return strings.Join(parts, "\x1f"), true
}

func (p *Panel) handleImportCSV(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if ReadDeadlineProbe != nil {
		ReadDeadlineProbe(w)
	}
	res, ok := p.guard(w, r, s, "create")
	if !ok {
		return
	}
	if res.Readonly {
		writeErr(w, http.StatusForbidden, "readonly", "This resource is read-only.")
		return
	}
	if err := p.CheckTenantCollection(r.Context(), res.Dataset, res.Collection); err != nil {
		coreErr(w, err)
		return
	}
	release, ok := p.acquireCSVImport()
	if !ok {
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "snapshot_import_busy"})
		return
	}
	defer release()
	if err := p.openBody(w, r, p.importBodyOptions()); err != nil {
		if !writeBodyFailure(w, err) {
			writeErr(w, http.StatusBadRequest, "bad_request", "Could not read uploaded CSV.")
		}
		return
	}
	var rd io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(5 << 20); err != nil {
			if !writeBodyFailure(w, err) {
				writeErr(w, http.StatusBadRequest, "bad_request", "Could not read uploaded CSV.")
			}
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Attach a CSV file.")
			return
		}
		defer f.Close()
		rd = f
	}
	cr := csv.NewReader(rd)
	cr.FieldsPerRecord = -1
	headers, err := cr.Read()
	if err != nil {
		if !writeBodyFailure(w, err) {
			writeErr(w, http.StatusBadRequest, "bad_request", "CSV is empty or malformed.")
		}
		return
	}
	// Map CSV column index to schema field name (case-insensitive name or label).
	colField := make([]string, len(headers))
	for i, h := range headers {
		hNorm := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\xef\xbb\xbf")))
		if hNorm == "id" {
			colField[i] = "id"
			continue
		}
		for _, f := range res.Fields {
			if strings.ToLower(f.Name) == hNorm || strings.ToLower(f.Label) == hNorm {
				colField[i] = f.Name
				break
			}
		}
	}

	flag := func(keys ...string) bool {
		for _, k := range keys {
			v := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(k)))
			if v == "" && r.MultipartForm != nil {
				if vs := r.MultipartForm.Value[k]; len(vs) > 0 {
					v = strings.ToLower(strings.TrimSpace(vs[0]))
				}
			}
			if v == "1" || v == "true" {
				return true
			}
		}
		return false
	}
	dryRun := flag("dryRun", "dry_run")
	atomic := flag("atomic", "allOrNothing")

	principal := p.Principal(r.Context(), s)
	uniqueSpecs := p.collectionUniqueSpecs(r.Context(), res.Dataset, res.Collection)
	seenUnique := make([]map[string]bool, len(uniqueSpecs))
	for i := range uniqueSpecs {
		seenUnique[i] = map[string]bool{}
	}
	if len(uniqueSpecs) > 0 {
		if existing, err := p.svc.ListRecords(r.Context(), domain.OfflinePrincipal{}, res.Dataset, res.Collection); err == nil {
			for _, rec := range existing {
				for i, spec := range uniqueSpecs {
					if key, ok := uniqueTupleKey(spec, rec.Data); ok {
						seenUnique[i][key] = true
					}
				}
			}
		}
	}
	seenIDs := map[string]bool{}

	type preparedRow struct {
		rowNum int
		rawID  string
		data   map[string]any
	}
	var prepared []preparedRow
	failed := 0
	rowErrors := []map[string]any{}
	rowNum := 1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeErr(w, http.StatusRequestEntityTooLarge, "payload_too_large", "The CSV import is larger than the snapshot limit.")
				return
			}
			if b := bodyState(r); b != nil && b.failure != nil {
				writeBodyFailure(w, b.failure)
				return
			}
			failed++
			rowErrors = append(rowErrors, map[string]any{"row": rowNum, "error": err.Error()})
			continue
		}
		rawID := ""
		rawData := map[string]any{}
		for i, val := range rec {
			if i >= len(colField) || colField[i] == "" {
				continue
			}
			if colField[i] == "id" {
				rawID = strings.TrimSpace(val)
				continue
			}
			rawData[colField[i]] = val
		}
		data, errs := normalize(res, rawData, false)
		for k, v := range p.checkMediaFields(r.Context(), res, data) {
			errs[k] = v
		}
		if len(errs) > 0 {
			failed++
			rowErrors = append(rowErrors, map[string]any{"row": rowNum, "fields": errs})
			continue
		}
		for k, v := range data {
			if v == nil && !preservesNullAttributes(res, k, rawData) && !(res.Strict && strictNullable(res, k)) {
				delete(data, k)
			}
		}
		data = p.uniqueData(r.Context(), res.Dataset, res.Collection, data, false)
		stampTenant(r.Context(), res, data)

		if rawID != "" {
			if seenIDs[rawID] {
				failed++
				rowErrors = append(rowErrors, map[string]any{
					"row":    rowNum,
					"error":  "Duplicate record ID in CSV.",
					"fields": map[string]string{"id": "Duplicate record ID in CSV."},
				})
				continue
			}
			if _, err := p.svc.GetRecord(r.Context(), domain.OfflinePrincipal{}, res.Dataset, res.Collection, rawID); err == nil {
				failed++
				rowErrors = append(rowErrors, map[string]any{
					"row":    rowNum,
					"error":  p.recordErrorText(r.Context(), res.Dataset, res.Collection, domain.ErrDuplicate),
					"fields": map[string]string{"id": "A record with this ID already exists."},
				})
				continue
			}
		}

		uniqueConflict := false
		for i, spec := range uniqueSpecs {
			key, ok := uniqueTupleKey(spec, data)
			if !ok {
				continue
			}
			if seenUnique[i][key] {
				fieldErrs := map[string]string{}
				for _, f := range spec.Fields {
					if f != res.TenantField {
						fieldErrs[f] = "This value is already in use."
					}
				}
				failed++
				rowErrors = append(rowErrors, map[string]any{
					"row":    rowNum,
					"error":  "This value is already in use.",
					"fields": fieldErrs,
				})
				uniqueConflict = true
				break
			}
		}
		if uniqueConflict {
			continue
		}

		if rawID != "" {
			seenIDs[rawID] = true
		}
		for i, spec := range uniqueSpecs {
			if key, ok := uniqueTupleKey(spec, data); ok {
				seenUnique[i][key] = true
			}
		}
		prepared = append(prepared, preparedRow{rowNum: rowNum, rawID: rawID, data: data})
	}

	if dryRun {
		writeJSON(w, http.StatusOK, map[string]any{
			"dryRun":   true,
			"valid":    len(prepared),
			"imported": 0,
			"failed":   failed,
			"errors":   rowErrors,
		})
		return
	}
	if atomic && failed > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"atomic":   true,
			"imported": 0,
			"failed":   failed,
			"errors":   rowErrors,
		})
		return
	}

	imported := 0
	var createdIDs []string
	if atomic {
		txErr := p.svc.Atomic(ports.WithDatasets(r.Context(), res.Dataset), func(txCtx context.Context) error {
			createdIDs = createdIDs[:0]
			for _, pr := range prepared {
				created, err := p.svc.CreateRecord(txCtx, principal, res.Dataset, res.Collection, pr.rawID, pr.data)
				if err != nil {
					failed++
					rowError := map[string]any{"row": pr.rowNum, "error": p.recordErrorText(r.Context(), res.Dataset, res.Collection, err)}
					if e := p.classifyRecordError(r.Context(), res.Dataset, res.Collection, err); e != nil && len(e.fields) > 0 {
						rowError["fields"] = e.fields
					}
					rowErrors = append(rowErrors, rowError)
					return errCSVImportRollback
				}
				createdIDs = append(createdIDs, created.ID)
			}
			return nil
		})
		if errors.Is(txErr, errCSVImportRollback) {
			writeJSON(w, http.StatusOK, map[string]any{
				"atomic":   true,
				"imported": 0,
				"failed":   failed,
				"errors":   rowErrors,
			})
			return
		}
		if txErr != nil {
			coreErr(w, txErr)
			return
		}
		imported = len(createdIDs)
		for _, id := range createdIDs {
			p.activity(r.Context(), s, res, id, "created")
		}
	} else {
		for _, pr := range prepared {
			created, err := p.svc.CreateRecord(r.Context(), principal, res.Dataset, res.Collection, pr.rawID, pr.data)
			if err != nil {
				failed++
				rowError := map[string]any{"row": pr.rowNum, "error": p.recordErrorText(r.Context(), res.Dataset, res.Collection, err)}
				if e := p.classifyRecordError(r.Context(), res.Dataset, res.Collection, err); e != nil && len(e.fields) > 0 {
					rowError["fields"] = e.fields
				}
				rowErrors = append(rowErrors, rowError)
				continue
			}
			createdIDs = append(createdIDs, created.ID)
			p.activity(r.Context(), s, res, created.ID, "created")
			imported++
		}
	}
	if imported > 0 {
		_ = p.meta.AddNotification(r.Context(), activeTenantID(r.Context()), s.Username,
			fmt.Sprintf("Imported %d %s", imported, res.Label),
			fmt.Sprintf("%d imported, %d failed.", imported, failed),
			"/r/"+res.Key())
	}
	resp := map[string]any{
		"imported": imported,
		"failed":   failed,
		"errors":   rowErrors,
	}
	if atomic {
		resp["atomic"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func (p *Panel) handleExportXLSX(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "export")
	if !ok {
		return
	}
	lq := parseList(r, res)
	if lq.QueryErr != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", lq.QueryErr.Error())
		return
	}
	if err := p.checkPIIFilters(r.Context(), s, res, lq); err != nil {
		coreErr(w, err)
		return
	}
	var all []Row
	var err error
	if lq.Trash {
		all, err = p.rows(r.Context(), s, res, true)
	} else {
		all, err = p.queryAllServer(r.Context(), s, res, buildServerListQuery(r.Context(), res, lq, true))
	}
	if err != nil {
		coreErr(w, err)
		return
	}
	filtered := make([]Row, 0, len(all))
	for _, row := range all {
		if matches(row, res, lq, false) {
			filtered = append(filtered, row)
		}
	}
	sortField := lq.Sort
	if sortField == "" {
		sortField = "id"
	}
	sortRows(filtered, sortField, lq.Desc)
	if ids := r.URL.Query().Get("ids"); ids != "" {
		want := strings.Split(ids, ",")
		kept := filtered[:0]
		for _, row := range filtered {
			if contains(want, row.ID) {
				kept = append(kept, row)
			}
		}
		filtered = kept
	}

	fields := exportFields(res, r.URL.Query().Get("columns"))
	xlsxBytes, err := buildXLSX(fields, cleanMarkdownRows(res, filtered, false))
	if err != nil {
		coreErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Collection+".xlsx"))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(xlsxBytes)
}

// exportFields selects the requested visible columns in order, falling back to all schema fields.
func exportFields(res schema.Resource, colsParam string) []schema.Field {
	colsParam = strings.TrimSpace(colsParam)
	if colsParam == "" {
		return res.Fields
	}
	var out []schema.Field
	seen := map[string]bool{}
	for _, raw := range strings.Split(colsParam, ",") {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		if f, ok := res.Field(name); ok {
			seen[name] = true
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return res.Fields
	}
	return out
}

// buildXLSX writes a minimal valid OOXML workbook with zero external dependencies.
func buildXLSX(fields []schema.Field, rows []Row) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writePart := func(name, body string) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(body))
		return err
	}

	if err := writePart("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
</Types>`); err != nil {
		return nil, err
	}
	if err := writePart("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`); err != nil {
		return nil, err
	}
	if err := writePart("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>
</workbook>`); err != nil {
		return nil, err
	}
	if err := writePart("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>`); err != nil {
		return nil, err
	}

	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeStrCell := func(ref, val string) {
		var esc bytes.Buffer
		_ = xml.EscapeText(&esc, []byte(csvSafe(val)))
		sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + esc.String() + `</t></is></c>`)
	}
	// Header row
	sheet.WriteString(`<row r="1">`)
	writeStrCell("A1", "id")
	for i, f := range fields {
		writeStrCell(xlsxCol(i+1)+"1", f.Name)
	}
	sheet.WriteString(`</row>`)
	// Data rows
	for rIdx, row := range rows {
		rn := fmt.Sprintf("%d", rIdx+2)
		sheet.WriteString(`<row r="` + rn + `">`)
		writeStrCell("A"+rn, row.ID)
		for cIdx, f := range fields {
			ref := xlsxCol(cIdx+1) + rn
			if v, ok := num(row.Data[f.Name]); ok && (f.Type == "integer" || f.Type == "number" || f.Type == "money" || f.Type == "decimal") {
				sheet.WriteString(fmt.Sprintf(`<c r="%s"><v>%v</v></c>`, ref, v))
			} else {
				writeStrCell(ref, str(row.Data[f.Name]))
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	if err := writePart("xl/worksheets/sheet1.xml", sheet.String()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xlsxCol(n int) string {
	var s string
	for n >= 0 {
		s = string(rune('A'+(n%26))) + s
		n = n/26 - 1
	}
	return s
}

func (p *Panel) handleViewsList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	resource := r.URL.Query().Get("resource")
	if resource == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "resource is required.")
		return
	}
	if ds, col, ok := strings.Cut(resource, "/"); !ok {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid resource.")
		return
	} else if _, err := p.Resource(r.Context(), ds, col); err != nil {
		coreErr(w, err)
		return
	}
	views, err := p.meta.ListViews(r.Context(), activeTenantID(r.Context()), s.Username, resource)
	if err != nil {
		coreErr(w, err)
		return
	}
	if views == nil {
		views = []meta.SavedView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"views": views})
}

func (p *Panel) handleViewCreate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	var body struct {
		Resource string `json:"resource"`
		Name     string `json:"name"`
		Query    string `json:"query"`
		Shared   bool   `json:"shared"`
	}
	if err := decode(r, &body); err != nil || strings.TrimSpace(body.Resource) == "" || strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "resource and name are required.")
		return
	}
	resKey := strings.TrimSpace(body.Resource)
	if ds, col, ok := strings.Cut(resKey, "/"); !ok {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid resource.")
		return
	} else if _, err := p.Resource(r.Context(), ds, col); err != nil {
		coreErr(w, err)
		return
	}
	v := meta.SavedView{
		ID:       randomToken(8),
		TenantID: activeTenantID(r.Context()),
		UserID:   s.Username,
		Resource: resKey,
		Name:     strings.TrimSpace(body.Name),
		Query:    strings.TrimPrefix(strings.TrimSpace(body.Query), "?"),
		Shared:   body.Shared,
	}
	if err := p.meta.PutView(r.Context(), v); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (p *Panel) handleViewDelete(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if err := p.meta.DeleteView(r.Context(), activeTenantID(r.Context()), r.PathValue("id"), s.Username); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
