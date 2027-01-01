package panel

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

// csvSafe prevents spreadsheet formula injection.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@	", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (p *Panel) handleExport(w http.ResponseWriter, r *http.Request, s meta.Session) {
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
	fields := exportFields(res, r.URL.Query().Get("columns"))
	var wantIDs []string
	if ids := r.URL.Query().Get("ids"); ids != "" {
		wantIDs = strings.Split(ids, ",")
	}
	customTabs := p.visibleTabs(r.Context(), s.Role, res)
	var activeCustomTab *Tab
	if len(customTabs) > 0 && lq.Tab != "" {
		if ct, ok := findCustomTab(customTabs, lq.Tab); ok {
			activeCustomTab = &ct
		}
	}

	isJSON := strings.HasSuffix(r.URL.Path, "/export.json")
	// Streamed SQL path: stream directly from fastygo/server's StreamRecords cursor iterator.
	if !isJSON && !lq.Trash && lq.Search == "" && (lq.Sort == "" || (lq.Sort == "id" && !lq.Desc)) && activeCustomTab == nil && !listHasDataTimestampPredicates(lq, res) {
		sq := buildServerListQuery(r.Context(), res, lq, true)
		if err := p.CheckTenantCollection(r.Context(), res.Dataset, res.Collection); err != nil {
			coreErr(w, err)
			return
		}
		headerWritten := false
		var cw *csv.Writer
		ensureHeader := func() {
			if headerWritten {
				return
			}
			headerWritten = true
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Collection+".csv"))
			_, _ = io.WriteString(w, "\ufeff")
			cw = csv.NewWriter(w)
			header := []string{"id"}
			for _, f := range fields {
				header = append(header, f.Name)
			}
			header = append(header, "createdAt", "updatedAt")
			_ = cw.Write(header)
		}
		n := 0
		err := p.svc.StreamRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, sq, func(rec domain.Record) error {
			if !recordInTenant(r.Context(), res, rec.Data) {
				return nil
			}
			if len(wantIDs) > 0 && !contains(wantIDs, rec.ID) {
				return nil
			}
			row := rowOf(rec)
			if !p.canRecord(r.Context(), s, res, "read", row) {
				return nil
			}
			row.Data = p.stripPII(r.Context(), s, res, row.Data)
			row = cleanMarkdownRows(res, []Row{row}, false)[0]
			ensureHeader()
			line := make([]string, 0, len(fields)+3)
			line = append(line, row.ID)
			for _, f := range fields {
				line = append(line, csvSafe(str(row.Data[f.Name])))
			}
			line = append(line, row.CreatedAt.Format(time.RFC3339), row.UpdatedAt.Format(time.RFC3339))
			if err := cw.Write(line); err != nil {
				return err
			}
			n++
			if n%100 == 0 {
				cw.Flush()
			}
			return nil
		})
		if err != nil && !headerWritten {
			coreErr(w, err)
			return
		}
		ensureHeader()
		cw.Flush()
		p.activity(r.Context(), s, res, "", "exported")
		return
	}

	var all []Row
	var err error
	if lq.Trash {
		all, err = p.rows(r.Context(), s, res, true)
	} else {
		all, err = p.queryAllServer(r.Context(), s, res, pushedListQuery(r.Context(), res, lq, activeCustomTab == nil))
	}
	if err != nil {
		coreErr(w, err)
		return
	}
	filtered := []Row{}
	for _, row := range all {
		if !p.canRecord(r.Context(), s, res, "read", row) {
			continue
		}
		if activeCustomTab != nil {
			if !matches(row, res, lq, true) || !matchesTab(row, *activeCustomTab) {
				continue
			}
		} else if !matches(row, res, lq, false) {
			continue
		}
		if len(wantIDs) > 0 && !contains(wantIDs, row.ID) {
			continue
		}
		filtered = append(filtered, row)
	}
	sortRows(filtered, lq.Sort, lq.Desc)
	filtered = cleanMarkdownRows(res, filtered, false)
	if isJSON {
		exportMarkdownFilename(w, res.Collection, cleanMarkdownRows(res, filtered, true))
		p.activity(r.Context(), s, res, "", "exported")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Collection+".csv"))
	_, _ = io.WriteString(w, "\ufeff")
	cw := csv.NewWriter(w)
	header := []string{"id"}
	for _, f := range fields {
		header = append(header, f.Name)
	}
	header = append(header, "createdAt", "updatedAt")
	_ = cw.Write(header)
	for _, row := range filtered {
		line := []string{row.ID}
		for _, f := range fields {
			line = append(line, csvSafe(str(row.Data[f.Name])))
		}
		line = append(line, row.CreatedAt.Format(time.RFC3339), row.UpdatedAt.Format(time.RFC3339))
		_ = cw.Write(line)
	}
	cw.Flush()
	p.activity(r.Context(), s, res, "", "exported")
}
