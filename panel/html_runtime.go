package panel

import (
	"context"
	"crypto/subtle"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/url"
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
}

var htmlTemplates = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="{{.Lang}}"{{if .Dark}} class="dark"{{end}} data-skin="{{.Skin}}" data-density="{{.Density}}">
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
</html>`))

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
<nav aria-label="Resources"><ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul>
<form method="post" action="{{.Base}}/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form>
</nav>
<main class="content">
<div class="page-head"><h1>{{.Title}}</h1>{{if .NewHref}}<a class="button primary" href="{{.NewHref}}">New</a>{{end}}</div>
{{if .Resource}}
<form method="get" role="search"><label>Search <input type="search" name="q" value="{{.Query}}"></label><button type="submit">Search</button></form>
<table class="data"><thead><tr>{{range .Columns}}<th>{{.}}</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>{{$href := .Href}}{{range $i, $c := .Cells}}<td>{{if eq $i 0}}<a href="{{$href}}">{{$c}}</a>{{else}}{{$c}}{{end}}</td>{{end}}</tr>{{else}}<tr><td>No records</td></tr>{{end}}</tbody></table>
<p>{{.Total}} records</p>
{{else}}
<ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul>
{{end}}
</main>
</div>
{{end}}`))

var htmlDetail = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<div class="shell">
<nav aria-label="Resources"><ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul></nav>
<main class="content">
<p><a href="{{.Resource}}">Back</a></p>
<div class="page-head"><h1>{{.Title}}</h1>{{if .EditHref}}<a class="button primary" href="{{.EditHref}}">Edit</a>{{end}}</div>
<dl>{{range .Fields}}<div class="detail-item"><dt>{{.Label}}</dt><dd>{{.Value}}</dd></div>{{end}}</dl>
</main>
</div>
{{end}}`))

var htmlForm = template.Must(template.Must(htmlTemplates.Clone()).Parse(`{{define "body"}}
<div class="shell">
<nav aria-label="Resources"><ul>{{range .Nav}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul></nav>
<main class="content">
<p><a href="{{.Resource}}">Back</a></p>
<h1>{{.Title}}</h1>
{{if .Error}}<p role="alert" class="error">{{.Error}}</p>{{end}}
<form method="post" action="{{.Action}}" class="card card-body stack">
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{if .Version}}<input type="hidden" name="version" value="{{.Version}}">{{end}}
{{range .FormFields}}
<div class="field">
<label for="f-{{.Name}}">{{.Label}}</label>
{{if .Options}}
<select id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}>
<option value="">—</option>
{{$val := .Value}}{{range .Options}}<option value="{{.}}"{{if eq . $val}} selected{{end}}>{{.}}</option>{{end}}
</select>
{{else if eq .Type "textarea"}}
<textarea id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}>{{.Value}}</textarea>
{{else if eq .Type "checkbox"}}
<input id="f-{{.Name}}" name="{{.Name}}" type="checkbox" value="true"{{if eq .Value "true"}} checked{{end}}>
{{else}}
<input id="f-{{.Name}}" name="{{.Name}}" type="{{.Type}}" value="{{.Value}}"{{if .Required}} required{{end}}>
{{end}}
{{if .Error}}<p role="alert" class="error">{{.Error}}</p>{{end}}
</div>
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
	}
}

func fsGlobCSS(p *Panel) (string, error) {
	entries, err := fs.ReadDir(p.cfg.UI, "assets")
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".css") {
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
	for _, res := range rs {
		if !p.Can(ctx, s.Role, res.Key(), "read") {
			continue
		}
		nav = append(nav, htmlNav{Label: res.Label, Href: "r/" + res.Dataset + "/" + res.Collection})
	}
	return nav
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
		if len(cols) == 6 {
			break
		}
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
		page.Rows = append(page.Rows, row)
	}
	page.Total = len(page.Rows)
	_ = filter
	_ = domain.ErrNotFound
	p.writeHTML(w, http.StatusOK, htmlList, page)
}

func (p *Panel) htmlDetail(w http.ResponseWriter, r *http.Request, s meta.Session, dataset, collection, id string) {
	res, err := p.Resource(r.Context(), dataset, collection)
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
		if f.Readonly || f.Name == res.TenantField {
			continue
		}
		out = append(out, htmlFormField{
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
		stampTenant(r.Context(), res, data)
		rec, err := p.svc.CreateRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, "", data)
		if err != nil {
			renderForm(http.StatusUnprocessableEntity, rawIn, nil, err.Error())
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
	rec, err := p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), dataset, collection, id, data, ver)
	if err != nil {
		renderForm(http.StatusUnprocessableEntity, rawIn, nil, err.Error())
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
