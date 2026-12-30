package panel

import (
	"html/template"
	"mime"
	"net/http"
	"strings"
)

func isTenantForm(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/x-www-form-urlencoded"
}

var tenantFallbackTemplate = template.Must(template.New("tenant-fallback").Parse(strings.Join([]string{
	`<div class="tenant-switch tenant-fallback"><form method="post" action="{{.Action}}">`,
	`<label class="tenant-label" for="tenant-fallback">{{.Label}}</label>`,
	`<select id="tenant-fallback" name="id">{{range .Tenants}}`,
	`<option value="{{.ID}}"{{if eq .ID $.Current}} selected{{end}} title="{{.Name}}">{{.Name}}</option>{{end}}</select>`,
	`<input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">{{.Submit}}</button></form></div>`,
}, "")))

// tenantFallback renders the native form used when JavaScript is disabled.
func (p *Panel) tenantFallback(r *http.Request) string {
	if p.cfg.Tenancy == nil {
		return ""
	}
	s, ok := p.session(r)
	if !ok {
		return ""
	}
	ctx, status, _, _ := p.resolveTenant(r, s)
	sc := tenantOf(ctx)
	if status != 0 || sc == nil || len(sc.all) < 2 {
		return ""
	}
	label, submit := "Workspace", "Switch"
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "ru") {
		label, submit = "Пространство", "Переключить"
	}
	if sc.label != "" && sc.label != "Workspace" {
		label = sc.label
	}
	var b strings.Builder
	err := tenantFallbackTemplate.Execute(&b, map[string]any{
		"Action": p.cfg.Path + "/api/tenant", "Label": label, "Submit": submit,
		"Tenants": sc.all, "Current": sc.current.ID, "CSRF": s.CSRF,
	})
	if err != nil {
		return ""
	}
	return b.String()
}
