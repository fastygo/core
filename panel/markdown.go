package panel

import (
	"fmt"
	"net/http"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
	"github.com/fastygo/core/schema"
)

func isMarkdownField(f schema.Field) bool {
	return f.Control == "markdown" || f.Column == "markdown"
}

func cleanMarkdownValue(v any) any { return cleanMarkdownValueDepth(v, 1) }

// cleanMarkdownValueDepth cleans nested Markdown values. Beyond
// maxNestingDepth it leaves the value unchanged instead of recursing further.
func cleanMarkdownValueDepth(v any, depth int) any {
	if depth > maxNestingDepth {
		return v
	}
	switch x := v.(type) {
	case string:
		return sanitize.MarkdownSource(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = cleanMarkdownValueDepth(item, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cleanMarkdownValueDepth(item, depth+1)
		}
		return out
	default:
		return v
	}
}

// cleanMarkdown copies only data containing Markdown fields, leaving stored data unchanged.
func cleanMarkdown(res schema.Resource, data map[string]any, render bool) map[string]any {
	if data == nil {
		return nil
	}
	var out map[string]any
	for _, f := range res.Fields {
		if !isMarkdownField(f) {
			continue
		}
		v, ok := data[f.Name]
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(data)+1)
			for k, val := range data {
				out[k] = val
			}
		}
		clean := cleanMarkdownValue(v)
		out[f.Name] = clean
		if render {
			key := f.Name + "__html"
			switch x := clean.(type) {
			case string:
				out[key] = sanitize.HTML(renderMarkdown(x))
			case map[string]any:
				rendered := make(map[string]any, len(x))
				for locale, item := range x {
					if text, ok := item.(string); ok {
						rendered[locale] = sanitize.HTML(renderMarkdown(text))
					}
				}
				out[key] = rendered
			}
		}
	}
	if out == nil {
		return data
	}
	return out
}

func cleanMarkdownRows(res schema.Resource, rows []Row, render bool) []Row {
	has := false
	for _, f := range res.Fields {
		if isMarkdownField(f) {
			has = true
			break
		}
	}
	if !has {
		return rows
	}
	out := make([]Row, len(rows))
	for i, row := range rows {
		row.Data = cleanMarkdown(res, row.Data, render)
		out[i] = row
	}
	return out
}

func markdownRow(res schema.Resource, row Row) Row {
	row.Data = cleanMarkdown(res, row.Data, true)
	return row
}

func (p *Panel) handleExportJSON(w http.ResponseWriter, r *http.Request, s meta.Session) {
	p.handleExport(w, r, s)
}

func exportMarkdownFilename(w http.ResponseWriter, collection string, rows []Row) {
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", collection+".json"))
	writeJSON(w, http.StatusOK, map[string]any{"records": rows})
}

func (p *Panel) handleMarkdownPreview(w http.ResponseWriter, r *http.Request, s meta.Session) {
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	clean := sanitize.MarkdownSource(body.Markdown)
	writeJSON(w, http.StatusOK, map[string]any{"markdown": clean, "html": sanitize.HTML(renderMarkdown(clean))})
}
