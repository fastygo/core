package panel

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// HTMLRuntime serves server-rendered pages that work without JavaScript.
// It is enabled by Config.HTMLRuntime (the adminity -tags html build).

type htmlPage struct {
	Title      string
	Brand      string
	Base       string
	CSS        string
	Theme      string
	Skin       string
	Density    string
	Lang       string
	Dark       bool
	CSRF       string
	User       string
	Error      string
	Nav        []htmlNav
	Columns    []string
	Rows       []htmlRow
	Fields     []htmlField
	Query      string
	Resource   string
	Total      int
	Action     string
	Version    int64
	EditHref   string
	NewHref    string
	FormFields []htmlFormField
	Tabs       []htmlLink
	Pages      []htmlLink
	PageInfo   string
	Return     string
	MenuOpen   bool
	MenuHref   string
	CloseHref  string
}

type htmlLink struct {
	Label   string
	Href    string
	Current bool
	Count   int
	Badge   bool
}

type htmlNav struct {
	Label string
	Href  string
}

type htmlRow struct {
	Href  string
	Cells []string
}

type htmlField struct {
	Label string
	Value string
}

type htmlFormField struct {
	Name     string
	Label    string
	Type     string
	Value    string
	Required bool
	Error    string
	Options  []string
	Readonly bool
}

var htmlTemplates = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="{{.Lang}}"{{if .Dark}} class="dark"{{end}} data-theme="{{.Theme}}" data-skin="{{.Skin}}" data-density="{{.Density}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>{{.Title}} · {{.Brand}}</title>
<base href="{{.Base}}/">
{{if .CSS}}<link rel="stylesheet" href="{{.CSS}}">{{end}}
</head>
<body>
{{template "body" .}}
</body>
</html>
{{define "chrome"}}
<a class="button only-mobile" href="{{.MenuHref}}">Menu</a>
<details class="nav-disclosure" open>
<summary>Navigation</summary>
<nav aria-label="Resources"><ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul>
<details class="menu account-menu">
<summary>Account</summary>
<form method="post" action="{{.Base}}/prefs" class="prefs">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="return" value="{{.Return}}">
<label>Theme <select name="theme"><option value="system"{{if eq .Theme "system"}} selected{{end}}>System</option><option value="light"{{if eq .Theme "light"}} selected{{end}}>Light</option><option value="dark"{{if eq .Theme "dark"}} selected{{end}}>Dark</option></select></label>
<button type="submit">Apply</button>
</form>
<form method="post" action="{{.Base}}/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form>
</details>
</nav>
</details>
<dialog class="sheet" id="nav-sheet"{{if .MenuOpen}} open{{end}} aria-label="Menu">
<nav aria-label="Resources"><ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul></nav>
<p><a href="{{.CloseHref}}">Close</a></p>
</dialog>
{{end}}
`))

var htmlLogin = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<main class="login">
<form method="post" action="{{.Base}}/login" class="card">
<h1>{{.Brand}}</h1>
{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}
<label>Username <input name="username" autocomplete="username" required></label>
<label>Password <input name="password" type="password" autocomplete="current-password" required></label>
<button type="submit" class="primary">Sign in</button>
</form>
</main>
{{end}}`))

var htmlList = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<div class="shell">
{{template "chrome" .}}
<main class="content">
<div class="page-head"><h1>{{.Title}}</h1>{{if .NewHref}}<a class="button primary" href="{{.NewHref}}">New</a>{{end}}</div>
{{if .Resource}}
<form method="get" role="search"><label>Search <input type="search" name="q" value="{{.Query}}"></label><button type="submit">Search</button></form>
{{if .Tabs}}<nav class="tabs" aria-label="Tabs">{{range .Tabs}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Label}}{{if .Badge}} <span class="badge pill">{{.Count}}</span>{{end}}</a>{{end}}</nav>{{end}}
<table class="data"><thead><tr>{{range .Columns}}<th>{{.}}</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>{{$href := .Href}}{{range $i, $c := .Cells}}<td>{{if eq $i 0}}<a href="{{$href}}">{{$c}}</a>{{else}}{{$c}}{{end}}</td>{{end}}</tr>{{else}}<tr><td>No records</td></tr>{{end}}</tbody></table>
<p>{{.Total}} records</p>
{{if .Pages}}<nav class="pagination" aria-label="Pagination">{{range .Pages}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Label}}</a>{{end}}<span>{{.PageInfo}}</span></nav>{{end}}
{{else}}
<ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul>
{{end}}
</main>
</div>
{{end}}`))

var htmlDetail = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<div class="shell">
{{template "chrome" .}}
<main class="content">
<p><a href="{{.Resource}}">Back</a></p>
<div class="page-head"><h1>{{.Title}}</h1>{{if .EditHref}}<a class="button primary" href="{{.EditHref}}">Edit</a>{{end}}</div>
<dl>{{range .Fields}}<div class="detail-item"><dt>{{.Label}}</dt><dd>{{.Value}}</dd></div>{{end}}</dl>
</main>
</div>
{{end}}`))

var htmlForm = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<div class="shell">
{{template "chrome" .}}
<main class="content">
<p><a href="{{.Resource}}">Back</a></p>
<h1>{{.Title}}</h1>
{{if .Error}}<p role="alert" class="error">{{.Error}}</p>{{end}}
<form method="post" action="{{.Action}}" class="card card-body stack">
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{if .Version}}<input type="hidden" name="version" value="{{.Version}}">{{end}}
{{range .FormFields}}
{{if eq .Type "attribute-marker"}}{{if not .Readonly}}<input type="hidden" name="_attributes.{{.Name}}" value="1">{{end}}
{{else if eq .Type "attribute-error"}}<div class="field"><label>{{.Label}}</label><p role="alert" class="error">{{.Error}}</p></div>
{{else}}
<div class="field">
<label for="f-{{.Name}}">{{.Label}}</label>
{{if .Options}}
{{if .Readonly}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<select id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}{{if .Readonly}} disabled{{end}}>
<option value="">—</option>
{{$val := .Value}}{{range .Options}}<option value="{{.}}"{{if eq . $val}} selected{{end}}>{{.}}</option>{{end}}
</select>
{{else if eq .Type "textarea"}}
<textarea id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}{{if .Readonly}} readonly{{end}}>{{.Value}}</textarea>
{{else if eq .Type "attribute-boolean"}}
<select id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}{{if .Readonly}} disabled{{end}}>
<option value="">—</option>
<option value="true"{{if eq .Value "true"}} selected{{end}}>true</option>
<option value="false"{{if eq .Value "false"}} selected{{end}}>false</option>
</select>
{{else if eq .Type "checkbox"}}
<input id="f-{{.Name}}" name="{{.Name}}" type="checkbox" value="true"{{if eq .Value "true"}} checked{{end}}{{if .Readonly}} disabled{{end}}>
{{else}}
<input id="f-{{.Name}}" name="{{.Name}}" type="{{.Type}}" value="{{.Value}}"{{if .Required}} required{{end}}{{if .Readonly}} readonly{{end}}>
{{end}}
{{if .Error}}<p role="alert" class="error">{{.Error}}</p>{{end}}
</div>
{{end}}
{{end}}
<div class="row"><button type="submit" class="primary">Save</button><a href="{{.Resource}}">Cancel</a></div>
</form>
</main>
</div>
{{end}}`))

func cookieOr(r *http.Request, name, fallback string) string {
	if c, err := r.Cookie(name); err == nil && c.Value != "" {
		return c.Value
	}
	return fallback
}

func (p *Panel) htmlBase(r *http.Request, title string) htmlPage {
	theme := cookieOr(r, "adminity.theme", "system")
	if theme != "light" && theme != "dark" {
		theme = "system"
	}
	css := ""
	if p.cfg.UI != nil {
		if entries, err := fsGlobCSS(p); err == nil {
			css = entries
		}
	}
	return htmlPage{
		Title: title, Brand: p.cfg.Brand, Base: p.cfg.Path, CSS: css,
		Theme: theme, Skin: cookieOr(r, "adminity.skin", "sky"), Density: cookieOr(r, "adminity.density", "comfortable"),
		Lang: cookieOr(r, "adminity.locale", "en"), Dark: theme == "dark",
		Return: r.URL.RequestURI(), MenuOpen: r.URL.Query().Get("menu") == "1",
		MenuHref: withQuery(r.URL, "menu", "1"), CloseHref: withQuery(r.URL, "menu", ""),
	}
}

// withQuery returns the request URL with one query parameter set (or removed when value is empty).
func withQuery(u *url.URL, key, value string) string {
	q := u.Query()
	if value == "" {
		q.Del(key)
	} else {
		q.Set(key, value)
	}
	out := u.Path
	if enc := q.Encode(); enc != "" {
		out += "?" + enc
	}
	return out
}

// htmlPrefsPost stores appearance preferences in cookies so the server can render the saved
// theme, skin and density on the first paint, without JavaScript and without a flash.
func (p *Panel) htmlPrefsPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid request.", http.StatusBadRequest)
		return
	}
	if s, ok := p.session(r); ok && !csrfMatch(r.PostForm.Get("csrf"), s.CSRF) {
		http.Error(w, "Missing or invalid CSRF token.", http.StatusForbidden)
		return
	}
	allowed := map[string][]string{
		"adminity.theme":   {"system", "light", "dark"},
		"adminity.skin":    {"sky", "minimal", "grafite"},
		"adminity.density": {"comfortable", "compact"},
		"adminity.locale":  {"en", "ru"},
	}
	for cookie, values := range allowed {
		field := strings.TrimPrefix(cookie, "adminity.")
		v := r.PostForm.Get(field)
		if v == "" {
			continue
		}
		ok := false
		for _, a := range values {
			ok = ok || a == v
		}
		if !ok {
			http.Error(w, "Invalid preference.", http.StatusBadRequest)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: v, Path: "/", SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil, MaxAge: 365 * 24 * 3600})
	}
	back := r.PostForm.Get("return")
	local := (back == p.cfg.Path || strings.HasPrefix(back, p.cfg.Path+"/")) && !strings.HasPrefix(back, "//") && !strings.Contains(back, "\\")
	if !local {
		back = p.cfg.Path + "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func fsGlobCSS(p *Panel) (string, error) {
	entries, err := fs.ReadDir(p.cfg.UI, "assets")
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		// The panel stylesheet is index-*.css; lazily loaded chunks (EditorY) add other CSS files.
		if strings.HasPrefix(e.Name(), "index-") && strings.HasSuffix(e.Name(), ".css") {
			return "assets/" + e.Name(), nil
		}
	}
	return "", fs.ErrNotExist
}

func (p *Panel) writeHTML(w http.ResponseWriter, status int, t *template.Template, page htmlPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = t.ExecuteTemplate(w, "page", page)
}

func (p *Panel) htmlNav(ctx context.Context, s meta.Session) []htmlNav {
	rs, err := p.resources(ctx)
	if err != nil {
		return nil
	}
	var nav []htmlNav
	checkCtx := p.TenantContext(ctx)
	for _, res := range rs {
		if !p.Can(ctx, s.Role, res.Key(), "read") || domain.CheckTenantCollection(checkCtx, res.Dataset, res.Collection) != nil {
			continue
		}
		nav = append(nav, htmlNav{Label: res.Label, Href: "r/" + res.Dataset + "/" + res.Collection})
	}
	return nav
}

func (p *Panel) htmlTenantDenied(w http.ResponseWriter, err error) bool {
	if errors.Is(err, domain.ErrTenantUnconfigured) {
		coreErr(w, err)
		return true
	}
	return false
}

func (p *Panel) serveHTML(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, p.cfg.Path), "/")
	if strings.HasPrefix(rel, "assets/") || (rel != "" && strings.Contains(rel, ".") && !strings.HasPrefix(rel, "r/")) {
		if p.cfg.UI != nil {
			http.ServeFileFS(w, r, p.cfg.UI, rel)
			return
		}
	}
	if rel == "login" && r.Method == http.MethodPost {
		p.htmlLoginPost(w, r)
		return
	}
	if rel == "prefs" && r.Method == http.MethodPost {
		p.htmlPrefsPost(w, r)
		return
	}
	if rel == "logout" && r.Method == http.MethodPost {
		p.htmlLogoutPost(w, r)
		return
	}
	s, ok := p.session(r)
	if !ok || rel == "login" {
		page := p.htmlBase(r, "Sign in")
		p.writeHTML(w, http.StatusOK, htmlLogin, page)
		return
	}
	// HTML pages resolve the active tenant like the JSON API does, so tenant rules apply.
	if ctx, status, _, _ := p.resolveTenant(r, s); status == 0 {
		r = r.WithContext(ctx)
	}
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) >= 3 && parts[0] == "r" {
		if len(parts) == 4 && parts[3] == "new" {
			p.htmlRecordForm(w, r, s, parts[1], parts[2], "")
			return
		}
		if len(parts) == 5 && parts[4] == "edit" {
			p.htmlRecordForm(w, r, s, parts[1], parts[2], parts[3])
			return
		}
		if len(parts) >= 4 {
			p.htmlDetail(w, r, s, parts[1], parts[2], parts[3])
			return
		}
		p.htmlResourceList(w, r, s, parts[1], parts[2])
		return
	}
	page := p.htmlBase(r, p.cfg.Brand)
	page.CSRF = s.CSRF
	page.User = s.Name
	page.Nav = p.htmlNav(r.Context(), s)
	p.writeHTML(w, http.StatusOK, htmlList, page)
}

func (p *Panel) htmlLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid request.", http.StatusBadRequest)
		return
	}
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil && host != "" {
		ip = host
	}
	page := p.htmlBase(r, "Sign in")
	if p.tooManyAttempts(ip) {
		page.Error = "Too many attempts. Wait a minute."
		p.writeHTML(w, http.StatusTooManyRequests, htmlLogin, page)
		return
	}
	id, provider, err := p.cfg.Auth.Authenticate(r.Context(), strings.TrimSpace(r.PostForm.Get("username")), r.PostForm.Get("password"))
	if err != nil {
		p.noteAttempt(ip)
		page.Error = "These credentials do not match."
		p.writeHTML(w, http.StatusUnauthorized, htmlLogin, page)
		return
	}
	role := id.Role
	if assigned, err := p.meta.UserRole(r.Context(), id.Username); err == nil && assigned != "" {
		role = assigned
	}
	token := randomToken(32)
	s := meta.Session{
		TokenHash: hashToken(token), UserID: id.ID, Username: id.Username, Name: id.Name, Role: role,
		Provider: provider, CSRF: randomToken(24), ExpiresAt: time.Now().Add(12 * time.Hour),
	}
	if err := p.meta.PutSession(r.Context(), s); err != nil {
		coreErr(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil, Expires: s.ExpiresAt})
	http.Redirect(w, r, p.cfg.Path+"/", http.StatusSeeOther)
}

func (p *Panel) htmlLogoutPost(w http.ResponseWriter, r *http.Request) {
	s, ok := p.session(r)
	if ok {
		_ = r.ParseForm()
		if r.PostForm.Get("csrf") != s.CSRF {
			http.Error(w, "Missing or invalid CSRF token.", http.StatusForbidden)
			return
		}
		_ = p.meta.DeleteSession(r.Context(), s.TokenHash)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	http.Redirect(w, r, p.cfg.Path+"/login", http.StatusSeeOther)
}

func cellText(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (p *Panel) htmlResourceList(w http.ResponseWriter, r *http.Request, s meta.Session, dataset, collection string) {
	res, err := p.Resource(r.Context(), dataset, collection)
	if p.htmlTenantDenied(w, err) {
		return
	}
	if err != nil || !p.Can(r.Context(), s.Role, res.Key(), "read") {
		http.NotFound(w, r)
		return
	}
	filter := map[string]string{}
	if res.TenantField != "" {
		filter[res.TenantField] = activeTenantID(r.Context())
	}
	recs, err := p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection)
	if err != nil {
		coreErr(w, err)
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	var cols []schema.Field
	for _, f := range res.Fields {
		if f.Column == "hidden" {
			continue
		}
		cols = append(cols, f)
	}
	page := p.htmlBase(r, res.Label)
	page.CSRF = s.CSRF
	page.Nav = p.htmlNav(r.Context(), s)
	page.Resource = res.Key()
	if p.Can(r.Context(), s.Role, res.Key(), "create") && !res.Readonly {
		page.NewHref = "r/" + res.Dataset + "/" + res.Collection + "/new"
	}
	page.Query = r.URL.Query().Get("q")
	for _, f := range cols {
		page.Columns = append(page.Columns, f.Label)
	}
	// Both runtimes end every list with the record's Updated column (Svelte List.svelte does the same).
	page.Columns = append(page.Columns, map[string]string{"ru": "Изменено"}[page.Lang]+"")
	if page.Lang != "ru" {
		page.Columns[len(page.Columns)-1] = "Updated"
	}
	type tabbedRow struct {
		row htmlRow
		tab string
	}
	var all []tabbedRow
	for _, rec := range recs {
		if !recordInTenant(r.Context(), res, rec.Data) {
			continue
		}
		data := p.stripPII(r.Context(), s, res, rec.Data)
		if q != "" {
			matched := false
			for _, v := range data {
				if strings.Contains(strings.ToLower(cellText(v)), q) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		row := htmlRow{Href: "r/" + res.Dataset + "/" + res.Collection + "/" + url.PathEscape(rec.ID)}
		for _, f := range cols {
			row.Cells = append(row.Cells, cellText(data[f.Name]))
		}
		row.Cells = append(row.Cells, rec.UpdatedAt.UTC().Format("2006-01-02 15:04"))
		tab := ""
		if res.TabField != "" {
			tab = cellText(data[res.TabField])
		}
		all = append(all, tabbedRow{row: row, tab: tab})
	}
	// Tabs are links (?tab=), so they work without JavaScript.
	tab := r.URL.Query().Get("tab")
	if res.TabField != "" {
		counts := map[string]int{}
		for _, tr := range all {
			counts[tr.tab]++
		}
		keys := make([]string, 0, len(counts))
		for k := range counts {
			if k != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		base := *r.URL
		page.Tabs = append(page.Tabs, htmlLink{Label: "All", Href: withQuery(&base, "tab", ""), Current: tab == "", Count: len(all), Badge: true})
		for _, k := range keys {
			page.Tabs = append(page.Tabs, htmlLink{Label: k, Href: withQuery(&base, "tab", k), Current: tab == k, Count: counts[k], Badge: true})
		}
	}
	var rows []htmlRow
	for _, tr := range all {
		if res.TabField != "" && tab != "" && tr.tab != tab {
			continue
		}
		rows = append(rows, tr.row)
	}
	page.Total = len(rows)
	// Pagination links (?page=) keep long lists usable without JavaScript.
	const perPage = 25
	pages := (len(rows) + perPage - 1) / perPage
	current, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if current < 1 {
		current = 1
	}
	if pages > 0 && current > pages {
		current = pages
	}
	start := (current - 1) * perPage
	end := start + perPage
	if start > len(rows) {
		start = len(rows)
	}
	if end > len(rows) {
		end = len(rows)
	}
	page.Rows = rows[start:end]
	if pages > 1 {
		base := *r.URL
		bq := base.Query()
		bq.Del("menu")
		base.RawQuery = bq.Encode()
		if current > 1 {
			page.Pages = append(page.Pages, htmlLink{Label: "Previous", Href: withQuery(&base, "page", strconv.Itoa(current-1))})
		}
		for i := 1; i <= pages; i++ {
			page.Pages = append(page.Pages, htmlLink{Label: strconv.Itoa(i), Href: withQuery(&base, "page", strconv.Itoa(i)), Current: i == current})
		}
		if current < pages {
			page.Pages = append(page.Pages, htmlLink{Label: "Next", Href: withQuery(&base, "page", strconv.Itoa(current+1))})
		}
		page.PageInfo = "Page " + strconv.Itoa(current) + " of " + strconv.Itoa(pages)
	}
	_ = filter
	_ = domain.ErrNotFound
	p.writeHTML(w, http.StatusOK, htmlList, page)
}

func (p *Panel) htmlDetail(w http.ResponseWriter, r *http.Request, s meta.Session, dataset, collection, id string) {
	res, err := p.Resource(r.Context(), dataset, collection)
	if p.htmlTenantDenied(w, err) {
		return
	}
	if err != nil || !p.Can(r.Context(), s.Role, res.Key(), "read") {
		http.NotFound(w, r)
		return
	}
	rec, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, id)
	if err != nil || !recordInTenant(r.Context(), res, rec.Data) {
		http.NotFound(w, r)
		return
	}
	data := p.stripPII(r.Context(), s, res, rec.Data)
	page := p.htmlBase(r, cellText(data[res.TitleField]))
	if page.Title == "" {
		page.Title = rec.ID
	}
	page.Nav = p.htmlNav(r.Context(), s)
	page.Resource = "r/" + dataset + "/" + collection
	if p.Can(r.Context(), s.Role, res.Key(), "update") && !res.Readonly {
		page.EditHref = "r/" + dataset + "/" + collection + "/" + url.PathEscape(id) + "/edit"
	}
	for _, f := range res.Fields {
		page.Fields = append(page.Fields, htmlField{Label: f.Label, Value: cellText(data[f.Name])})
	}
	p.writeHTML(w, http.StatusOK, htmlDetail, page)
}

func htmlInputType(f schema.Field) string {
	switch f.Control {
	case "toggle":
		return "checkbox"
	case "number", "money", "decimal":
		return "number"
	case "date":
		return "date"
	case "datetime":
		return "datetime-local"
	case "textarea", "markdown":
		return "textarea"
	default:
		if f.Type == "email" {
			return "email"
		}
		return "text"
	}
}

func csrfMatch(got, want string) bool {
	return len(got) > 0 && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (p *Panel) buildHTMLFormFields(res schema.Resource, values map[string]any, errs map[string]string) []htmlFormField {
	var out []htmlFormField
	for _, f := range res.Fields {
		if f.Name == res.TenantField {
			continue
		}
		if len(f.AttributeSets) > 0 {
			if e := errs[f.Name]; e != "" {
				out = append(out, htmlFormField{Name: f.Name, Label: f.Label, Type: "attribute-error", Error: e, Readonly: true})
			}
			out = append(out, htmlAttributeFields(f, values, errs)...)
			out = append(out, htmlFormField{Name: f.Name, Type: "attribute-marker", Readonly: f.Readonly})
			continue
		}
		// Read-only fields (for example CRM pipeline, stage and status) are shown disabled, as in Svelte.
		out = append(out, htmlFormField{
			Readonly: f.Readonly,
			Name:     f.Name,
			Label:    f.Label,
			Type:     htmlInputType(f),
			Value:    cellText(values[f.Name]),
			Required: f.Required,
			Error:    errs[f.Name],
			Options:  f.Options,
		})
	}
	return out
}

func (p *Panel) htmlRecordForm(w http.ResponseWriter, r *http.Request, s meta.Session, dataset, collection, id string) {
	op := "create"
	if id != "" {
		op = "update"
	}
	res, err := p.Resource(r.Context(), dataset, collection)
	if p.htmlTenantDenied(w, err) {
		return
	}
	if err != nil || res.Readonly || !p.Can(r.Context(), s.Role, res.Key(), op) {
		http.NotFound(w, r)
		return
	}
	var existing *domain.Record
	values := map[string]any{}
	if id != "" {
		rec, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, id)
		if err != nil || !recordInTenant(r.Context(), res, rec.Data) {
			http.NotFound(w, r)
			return
		}
		existing = &rec
		for k, v := range p.stripPII(r.Context(), s, res, rec.Data) {
			values[k] = v
		}
	}

	title := "New " + res.Singular
	action := p.cfg.Path + "/r/" + dataset + "/" + collection + "/new"
	if id != "" {
		title = "Edit " + res.Singular
		action = p.cfg.Path + "/r/" + dataset + "/" + collection + "/" + url.PathEscape(id) + "/edit"
	}

	renderForm := func(status int, vals map[string]any, fieldErrs map[string]string, errMsg string) {
		page := p.htmlBase(r, title)
		page.CSRF = s.CSRF
		page.Nav = p.htmlNav(r.Context(), s)
		page.Resource = "r/" + dataset + "/" + collection
		page.Action = action
		if existing != nil {
			page.Version = existing.Version
		}
		page.Error = errMsg
		page.FormFields = p.buildHTMLFormFields(res, vals, fieldErrs)
		p.writeHTML(w, status, htmlForm, page)
	}

	if r.Method != http.MethodPost {
		renderForm(http.StatusOK, values, nil, "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		renderForm(http.StatusBadRequest, values, nil, "Invalid form submission.")
		return
	}
	if !csrfMatch(r.PostForm.Get("csrf"), s.CSRF) {
		http.Error(w, "Missing or invalid CSRF token.", http.StatusForbidden)
		return
	}
	rawIn := map[string]any{}
	for _, f := range res.Fields {
		if f.Readonly || f.Name == res.TenantField {
			continue
		}
		if len(f.AttributeSets) > 0 {
			selected := ""
			if f.AttributeSetField != "" {
				if v, ok := r.PostForm[f.AttributeSetField]; ok && len(v) > 0 {
					selected = strings.TrimSpace(v[0])
				} else {
					selected = str(values[f.AttributeSetField])
				}
			}
			if attrs, ok := htmlAttributeInput(r.PostForm, f, selected, values); ok {
				_, originalIsObject := values[f.Name].(map[string]any)
				if len(attrs) > 0 || (id != "" && (originalIsObject || f.Required)) {
					rawIn[f.Name] = attrs
				}
				continue
			}
		}
		if f.Control == "toggle" {
			rawIn[f.Name] = r.PostForm.Get(f.Name) == "true"
			continue
		}
		v := strings.TrimSpace(r.PostForm.Get(f.Name))
		if v == "" && id != "" && !f.Required {
			continue
		}
		rawIn[f.Name] = v
	}
	data, fieldErrs := normalize(res, rawIn, id != "")
	if len(fieldErrs) == 0 {
		fieldErrs = p.checkTreeParent(r.Context(), s, res, id, data)
	}
	if len(fieldErrs) > 0 {
		renderForm(http.StatusUnprocessableEntity, rawIn, fieldErrs, "Check the highlighted fields.")
		return
	}
	for k, v := range data {
		if v == nil {
			delete(data, k)
		}
	}
	if id == "" {
		data = p.uniqueData(r.Context(), res.Dataset, res.Collection, data, false)
		stampTenant(r.Context(), res, data)
		rec, err := p.svc.CreateRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, "", data)
		if err != nil {
			htmlRecordError(p, r, res.Dataset, res.Collection, err, renderForm, rawIn)
			return
		}
		p.activity(r.Context(), s, res, rec.ID, "created")
		p.addHistory(r.Context(), res, actor(s), rec.ID, "created", nil, rec.Data)
		http.Redirect(w, r, p.cfg.Path+"/r/"+dataset+"/"+collection+"/"+url.PathEscape(rec.ID), http.StatusSeeOther)
		return
	}
	var ver int64
	if existing != nil {
		ver = existing.Version
	}
	if existing != nil {
		submitted := map[string]any{}
		for _, f := range res.Fields {
			if f.Readonly || f.Required || f.Name == res.TenantField || f.Control == "toggle" || len(f.AttributeSets) > 0 {
				continue
			}
			if _, present := r.PostForm[f.Name]; present && strings.TrimSpace(r.PostForm.Get(f.Name)) == "" {
				if old, ok := existing.Data[f.Name]; ok && old != nil {
					submitted[f.Name] = ""
				}
			}
		}
		for k, v := range p.uniqueData(r.Context(), res.Dataset, res.Collection, submitted, true) {
			if v == nil {
				data[k] = nil
			}
		}
	}
	data = p.uniqueData(r.Context(), res.Dataset, res.Collection, data, true)
	rec, err := p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, id, data, ver)
	if err != nil {
		htmlRecordError(p, r, res.Dataset, res.Collection, err, renderForm, rawIn)
		return
	}
	p.activity(r.Context(), s, res, rec.ID, "updated")
	var before map[string]any
	if existing != nil {
		before = existing.Data
	}
	p.addHistory(r.Context(), res, actor(s), rec.ID, "updated", before, rec.Data)
	http.Redirect(w, r, p.cfg.Path+"/r/"+dataset+"/"+collection+"/"+url.PathEscape(rec.ID), http.StatusSeeOther)
}

func htmlRecordError(p *Panel, r *http.Request, ds, collection string, err error, render func(int, map[string]any, map[string]string, string), values map[string]any) {
	if e := p.classifyRecordError(r.Context(), ds, collection, err); e != nil {
		render(http.StatusUnprocessableEntity, values, e.fields, e.message)
		return
	}
	render(http.StatusUnprocessableEntity, values, nil, err.Error())
}
