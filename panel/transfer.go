package panel

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

func (p *Panel) handleImportCSV(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "create")
	if !ok {
		return
	}
	if res.Readonly {
		writeErr(w, http.StatusForbidden, "readonly", "This resource is read-only.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	var rd io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(5 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Could not read uploaded CSV.")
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
		writeErr(w, http.StatusBadRequest, "bad_request", "CSV is empty or malformed.")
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
	for _, pr := range prepared {
		created, err := p.svc.CreateRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, pr.rawID, pr.data)
		if err != nil {
			failed++
			rowError := map[string]any{"row": pr.rowNum, "error": p.recordErrorText(r.Context(), res.Dataset, res.Collection, err)}
			if e := p.classifyRecordError(r.Context(), res.Dataset, res.Collection, err); e != nil && len(e.fields) > 0 {
				rowError["fields"] = e.fields
			}
			rowErrors = append(rowErrors, rowError)
			if atomic {
				for _, id := range createdIDs {
					_, _ = p.svc.DeleteRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"atomic":   true,
					"imported": 0,
					"failed":   failed,
					"errors":   rowErrors,
				})
				return
			}
			continue
		}
		createdIDs = append(createdIDs, created.ID)
		if !atomic {
			p.activity(r.Context(), s, res, created.ID, "created")
		}
		imported++
	}
	if atomic {
		for _, id := range createdIDs {
			p.activity(r.Context(), s, res, id, "created")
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
