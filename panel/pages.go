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
	list := "" // "ul" or "ol" while a list is open
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">")
			list = ""
		}
	}
	openList := func(kind string) {
		if list != kind {
			closeList()
			b.WriteString("<" + kind + ">")
			list = kind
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
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	cells := func(line string) []string {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "|")
		line = strings.TrimSuffix(line, "|")
		parts := strings.Split(line, "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	}
	isDivider := func(line string) bool {
		t := strings.TrimSpace(line)
		if !strings.Contains(t, "|") || !strings.Contains(t, "-") {
			return false
		}
		return strings.Trim(t, "|-: ") == ""
	}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			closeList()
			continue
		}
		if strings.Contains(line, "|") && i+1 < len(lines) && isDivider(lines[i+1]) {
			closeList()
			b.WriteString("<table><thead><tr>")
			for _, c := range cells(line) {
				b.WriteString("<th>" + inline(c) + "</th>")
			}
			b.WriteString("</tr></thead><tbody>")
			i += 2
			for ; i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != ""; i++ {
				b.WriteString("<tr>")
				for _, c := range cells(lines[i]) {
					b.WriteString("<td>" + inline(c) + "</td>")
				}
				b.WriteString("</tr>")
			}
			i--
			b.WriteString("</tbody></table>")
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
		case strings.HasPrefix(line, "> ") || line == ">":
			closeList()
			b.WriteString("<blockquote><p>" + inline(strings.TrimSpace(strings.TrimPrefix(line, ">"))) + "</p></blockquote>")
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			openList("ul")
			b.WriteString("<li>" + inline(line[2:]) + "</li>")
		case mdOrderedRe.MatchString(line):
			openList("ol")
			b.WriteString("<li>" + inline(mdOrderedRe.ReplaceAllString(line, "")) + "</li>")
		default:
			closeList()
			b.WriteString("<p>" + inline(line) + "</p>")
		}
	}
	closeList()
	return sanitize.HTML(b.String())
}

var (
	mdCodeRe    = regexp.MustCompile("\x60([^\x60]+)\x60")
	mdBoldRe    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdItalicRe  = regexp.MustCompile(`\*([^*]+)\*`)
	mdOrderedRe = regexp.MustCompile(`^\d+[.)]\s+`)
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+|/[^)\s]*)\)`)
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
