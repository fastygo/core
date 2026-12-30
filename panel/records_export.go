package panel

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fastygo/core/meta"
)

// csvSafe prevents spreadsheet formula injection.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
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
	all, err := p.rows(r.Context(), s, res, lq.Trash)
	if err != nil {
		coreErr(w, err)
		return
	}
	filtered := []Row{}
	for _, row := range all {
		if matches(row, res, lq, false) {
			filtered = append(filtered, row)
		}
	}
	sortRows(filtered, lq.Sort, lq.Desc)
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
	filtered = cleanMarkdownRows(res, filtered, false)
	if strings.HasSuffix(r.URL.Path, "/export.json") {
		exportMarkdownFilename(w, res.Collection, cleanMarkdownRows(res, filtered, true))
		p.activity(r.Context(), s, res, "", "exported")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Collection+".csv"))
	_, _ = io.WriteString(w, "\ufeff")
	cw := csv.NewWriter(w)
	header := []string{"id"}
	for _, f := range res.Fields {
		header = append(header, f.Name)
	}
	header = append(header, "createdAt", "updatedAt")
	_ = cw.Write(header)
	for _, row := range filtered {
		line := []string{row.ID}
		for _, f := range res.Fields {
			line = append(line, csvSafe(str(row.Data[f.Name])))
		}
		line = append(line, row.CreatedAt.Format(time.RFC3339), row.UpdatedAt.Format(time.RFC3339))
		_ = cw.Write(line)
	}
	cw.Flush()
	p.activity(r.Context(), s, res, "", "exported")
}
