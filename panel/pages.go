package panel

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"strings"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
)

var pageSlugRe = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

// PageTable is a declarative table shown on a custom page.
type PageTable struct {
	Columns []string
	Rows    func(ctx context.Context, s meta.Session) ([][]string, error)
}

// PageField is one input field on a custom page form.
type PageField struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// PageForm is a declarative form on a custom page.
type PageForm struct {
	Fields      []PageField
	SubmitLabel string
	OnSubmit    func(ctx context.Context, s meta.Session, values map[string]string) (string, error)
}

// CustomPage registers a widget, Markdown, table and/or form page at /page/{slug}.
type CustomPage struct {
	Slug       string
	Title      string
	Icon       string
	Permission string
	Markdown   string
	Widgets    []Widget
	Table      *PageTable
	Form       *PageForm
}

// AddPage registers a custom page. Call it before serving requests.
func (p *Panel) AddPage(pg CustomPage) {
	if !pageSlugRe.MatchString(pg.Slug) || strings.TrimSpace(pg.Title) == "" {
		return
	}
	if pg.Icon == "" {
		pg.Icon = "file"
	}
	p.pages = append(p.pages, pg)
}

func (p *Panel) canSeePage(ctx context.Context, s meta.Session, pg CustomPage) bool {
	if pg.Permission == "" {
		return true
	}
	return p.Can(ctx, s.Role, pg.Permission, "read")
}

// renderMarkdown converts basic Markdown (headings, lists, code, bold, italic, links, paragraphs) to sanitized HTML.
func renderMarkdown(md string) string {
	if strings.TrimSpace(md) == "" {
		return ""
	}
	md = sanitize.MarkdownSource(md)
	var b strings.Builder
	inList := false
	closeList := func() {
		if inList {
			b.WriteString("</ul>")
			inList = false
		}
	}
	inline := func(s string) string {
		s = html.EscapeString(s)
		s = mdCodeRe.ReplaceAllString(s, "<code>$1</code>")
		s = mdBoldRe.ReplaceAllString(s, "<strong>$1</strong>")
		s = mdItalicRe.ReplaceAllString(s, "<em>$1</em>")
		s = mdLinkRe.ReplaceAllString(s, `<a href="$2">$1</a>`)
		return s
	}
	for _, raw := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			closeList()
			continue
		}
		switch {
		case strings.HasPrefix(line, "### "):
			closeList()
			b.WriteString("<h3>" + inline(line[4:]) + "</h3>")
		case strings.HasPrefix(line, "## "):
			closeList()
			b.WriteString("<h2>" + inline(line[3:]) + "</h2>")
		case strings.HasPrefix(line, "# "):
			closeList()
			b.WriteString("<h1>" + inline(line[2:]) + "</h1>")
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			if !inList {
				b.WriteString("<ul>")
				inList = true
			}
			b.WriteString("<li>" + inline(line[2:]) + "</li>")
		default:
			closeList()
			b.WriteString("<p>" + inline(line) + "</p>")
		}
	}
	closeList()
	return sanitize.HTML(b.String())
}

var (
	mdCodeRe   = regexp.MustCompile("\x60([^\x60]+)\x60")
	mdBoldRe   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdItalicRe = regexp.MustCompile(`\*([^*]+)\*`)
	mdLinkRe   = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+|/[^)\s]*)\)`)
)

func (p *Panel) handlePagesList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	out := []map[string]any{}
	for _, pg := range p.pages {
		if !p.canSeePage(r.Context(), s, pg) {
			continue
		}
		out = append(out, map[string]any{"slug": pg.Slug, "title": pg.Title, "icon": pg.Icon})
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": out})
}

func (p *Panel) handlePageGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	slug := r.PathValue("slug")
	for _, pg := range p.pages {
		if pg.Slug != slug || !p.canSeePage(r.Context(), s, pg) {
			continue
		}
		widgets := []Widget{}
		for _, wd := range pg.Widgets {
			if p.Can(r.Context(), s.Role, wd.Resource, "read") {
				widgets = append(widgets, wd)
			}
		}
		resp := map[string]any{
			"slug":    pg.Slug,
			"title":   pg.Title,
			"icon":    pg.Icon,
			"html":    renderMarkdown(pg.Markdown),
			"widgets": widgets,
		}
		if pg.Table != nil {
			var rows [][]string
			if pg.Table.Rows != nil {
				var err error
				rows, err = pg.Table.Rows(r.Context(), s)
				if err != nil {
					coreErr(w, err)
					return
				}
			}
			resp["table"] = map[string]any{"columns": pg.Table.Columns, "rows": rows}
		}
		if pg.Form != nil {
			resp["form"] = map[string]any{"fields": pg.Form.Fields, "submitLabel": pg.Form.SubmitLabel}
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	writeErr(w, http.StatusNotFound, "not_found", "Not found.")
}

func (p *Panel) handlePageWidget(w http.ResponseWriter, r *http.Request, s meta.Session) {
	slug, wid := r.PathValue("slug"), r.PathValue("widget")
	for _, pg := range p.pages {
		if pg.Slug != slug || !p.canSeePage(r.Context(), s, pg) {
			continue
		}
		for _, wd := range pg.Widgets {
			if wd.ID == wid {
				p.serveWidget(w, r, s, wd)
				return
			}
		}
	}
	writeErr(w, http.StatusNotFound, "not_found", "Not found.")
}

func (p *Panel) handlePageSubmit(w http.ResponseWriter, r *http.Request, s meta.Session) {
	slug := r.PathValue("slug")
	for _, pg := range p.pages {
		if pg.Slug != slug || !p.canSeePage(r.Context(), s, pg) || pg.Form == nil || pg.Form.OnSubmit == nil {
			continue
		}
		var body struct {
			Values map[string]string `json:"values"`
		}
		if err := decode(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
			return
		}
		if body.Values == nil {
			body.Values = map[string]string{}
		}
		errs := map[string]string{}
		clean := map[string]string{}
		for _, f := range pg.Form.Fields {
			v := strings.TrimSpace(body.Values[f.Name])
			if f.Required && v == "" {
				errs[f.Name] = "required"
			}
			clean[f.Name] = v
		}
		if len(errs) > 0 {
			writeFieldErrs(w, errs)
			return
		}
		msg, err := pg.Form.OnSubmit(r.Context(), s, clean)
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
		return
	}
	writeErr(w, http.StatusNotFound, "not_found", "Not found.")
}
