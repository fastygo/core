package panel

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// ExternalPlugin lets host apps register custom plugins without modifying Adminity.
type ExternalPlugin struct {
	Name      string
	Label     string
	Icon      string
	SuperOnly bool
	Handler   http.Handler
}

// RegisterPlugin registers a custom plugin at runtime.
func (p *Panel) RegisterPlugin(pl ExternalPlugin) {
	if pl.Name == "" {
		return
	}
	if pl.Label == "" {
		pl.Label = pl.Name
	}
	if pl.Icon == "" {
		pl.Icon = "puzzle"
	}
	p.mu.Lock()
	if p.extPlugins == nil {
		p.extPlugins = map[string]ExternalPlugin{}
	}
	p.extPlugins[pl.Name] = pl
	p.mu.Unlock()
}

// Notify adds a notification for a user ("*" broadcasts to all users) in the context's active tenant.
func (p *Panel) Notify(ctx context.Context, userID, title, body, url string) error {
	return p.meta.AddNotification(ctx, activeTenantID(ctx), userID, title, body, url)
}

// WriteLog writes a log entry scoped to the context's active tenant.
func (p *Panel) WriteLog(ctx context.Context, level, message string, attrs map[string]any) error {
	return p.meta.WriteLog(ctx, activeTenantID(ctx), level, message, attrs)
}

func (p *Panel) handleExtPlugin(w http.ResponseWriter, r *http.Request, s meta.Session) {
	name := r.PathValue("name")
	p.mu.Lock()
	pl, ok := p.extPlugins[name]
	p.mu.Unlock()
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "Plugin not found.")
		return
	}
	if (pl.SuperOnly && s.Role != "admin") || !p.Can(r.Context(), s.Role, "plugin:"+name, "read") {
		writeErr(w, http.StatusForbidden, "forbidden", "You may not open this plugin.")
		return
	}
	if pl.Handler == nil {
		writeJSON(w, http.StatusOK, map[string]any{"name": pl.Name, "label": pl.Label, "status": "ok"})
		return
	}
	pl.Handler.ServeHTTP(w, r.WithContext(p.TenantContext(r.Context())))
}

func (p *Panel) handleNotificationsList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	items, unread, err := p.meta.ListNotifications(r.Context(), activeTenantID(r.Context()), s.Username, 30)
	if err != nil {
		coreErr(w, err)
		return
	}
	if items == nil {
		items = []meta.Notification{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"notifications": items, "unread": unread})
}

func (p *Panel) handleNotificationRead(w http.ResponseWriter, r *http.Request, s meta.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid notification id.")
		return
	}
	if err := p.meta.MarkNotificationRead(r.Context(), activeTenantID(r.Context()), id, s.Username); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) handleNotificationReadAll(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if err := p.meta.MarkAllNotificationsRead(r.Context(), activeTenantID(r.Context()), s.Username); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) handleProfileGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	prof, err := p.meta.GetProfile(r.Context(), s.Username)
	if err != nil {
		prof = meta.Profile{
			Username:    s.Username,
			DisplayName: s.Name,
			Locale:      "en",
			Timezone:    "UTC",
		}
	}
	if prof.Email == "" {
		prof.Email = s.Email
	}
	hasAccount := p.accountProvider() != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"profile":           prof,
		"role":              s.Role,
		"provider":          s.Provider,
		"canChangePassword": hasAccount,
		"canChangeEmail":    hasAccount,
		"twoFactorEnabled":  s.TwoFactorEnabled,
	})
}

func (p *Panel) handleProfilePatch(w http.ResponseWriter, r *http.Request, s meta.Session) {
	var body struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Locale      string `json:"locale"`
		Timezone    string `json:"timezone"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	name := strings.TrimSpace(body.DisplayName)
	if name == "" {
		name = s.Name
	}
	loc := strings.ToLower(strings.TrimSpace(body.Locale))
	if !p.isAllowedLocale(loc) {
		loc = "en"
	}
	tz := strings.TrimSpace(body.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil || strings.HasPrefix(tz, "Local") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "validation", "message": "Check the highlighted fields.", "fields": map[string]string{"timezone": "invalid"}}})
		return
	}
	prof := meta.Profile{
		Username:    s.Username,
		DisplayName: name,
		Email:       strings.TrimSpace(body.Email),
		Locale:      loc,
		Timezone:    tz,
	}
	if err := p.meta.PutProfile(r.Context(), prof); err != nil {
		coreErr(w, err)
		return
	}
	_ = p.meta.UpdateUserName(r.Context(), s.Username, name)
	s.Name = name
	if sess := fgauth.Session(r.Context()); sess != nil {
		sess.Put("panel.name", name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": prof})
}

// handleMCPCall executes RBAC-checked read tools for AI assistants over MCP.
func (p *Panel) handleMCPCall(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "plugin:mcp", "read") {
		writeErr(w, http.StatusForbidden, "forbidden", "MCP plugin not allowed.")
		return
	}
	var body struct {
		Tool string         `json:"tool"`
		Args map[string]any `json:"args"`
	}
	if err := decode(r, &body); err != nil || body.Tool == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "tool is required.")
		return
	}
	switch body.Tool {
	case "list_resources":
		rs, err := p.resources(r.Context())
		if err != nil {
			coreErr(w, err)
			return
		}
		allowed := []map[string]any{}
		for _, res := range rs {
			if p.Can(r.Context(), s.Role, res.Key(), "read") {
				allowed = append(allowed, map[string]any{
					"dataset": res.Dataset, "collection": res.Collection, "label": res.Label,
					"readonly": res.Readonly, "fields": len(res.Fields),
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"tool": body.Tool, "result": allowed})
	case "query_records":
		ds := str(body.Args["dataset"])
		col := str(body.Args["collection"])
		res, err := p.Resource(r.Context(), ds, col)
		if err != nil {
			coreErr(w, err)
			return
		}
		if !p.Can(r.Context(), s.Role, res.Key(), "read") {
			writeErr(w, http.StatusForbidden, "forbidden", "Role cannot read this resource.")
			return
		}
		limit := 10
		if v, ok := num(body.Args["limit"]); ok && int(v) > 0 && int(v) <= 50 {
			limit = int(v)
		}
		var filter map[string]string
		if res.TenantField != "" {
			filter = map[string]string{res.TenantField: activeTenantID(r.Context())}
		}
		page, err := p.svc.QueryRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, domain.Query{
			Filter: filter,
			Limit:  limit,
			Cursor: str(body.Args["cursor"]),
		})
		if err != nil {
			coreErr(w, err)
			return
		}
		rows := make([]Row, 0, len(page.Records))
		for _, rec := range page.Records {
			row := rowOf(rec)
			row.Data = p.stripPII(r.Context(), s, res, row.Data)
			rows = append(rows, row)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"tool": body.Tool,
			"result": map[string]any{
				"records": rows, "nextCursor": page.NextCursor, "hasMore": page.NextCursor != "",
			},
		})
	default:
		writeErr(w, http.StatusBadRequest, "unknown_tool", "Unknown MCP tool.")
	}
}

// ActionRequest is passed to a CustomAction handler.
type ActionRequest struct {
	Session    meta.Session
	TenantID   string
	Dataset    string
	Collection string
	RecordID   string
	Record     *domain.Record
	IDs        []string
	Records    []domain.Record
	InTrash    bool
	Input      map[string]any
}

// ActionResult is returned to the panel UI after running a custom action.
type ActionResult struct {
	Message string         `json:"message,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

// CustomAction registers a declarative row, header or bulk action on a resource.
type CustomAction struct {
	Name       string
	Label      string
	Scope      string // "row", "header", or "bulk"
	AlsoRow    bool   // when Scope == "bulk", also offer the action on a single row
	Dataset    string
	Collection string
	Grant      string // defaults to "update"
	Tone       string // "", "primary", "danger"
	Confirm    string
	Fields     []schema.ActionField
	When       map[string][]string // record field must match one of the listed values
	WhenNot    map[string][]string // record field must match none of the listed values
	FromRecord bool                // prefill form fields from the record when run on one record
	InTrash    bool                // offer and run on trashed records only
	Run        func(ctx context.Context, req ActionRequest) (ActionResult, error)
}

// AddAction registers a custom row, header or bulk action on a resource.
func (p *Panel) AddAction(a CustomAction) {
	if a.Name == "" || a.Run == nil {
		return
	}
	if a.Label == "" {
		a.Label = a.Name
	}
	if a.Scope != "row" && a.Scope != "header" && a.Scope != "bulk" {
		a.Scope = "row"
	}
	if a.Grant == "" {
		a.Grant = "update"
	}
	p.mu.Lock()
	p.actions = append(p.actions, a)
	p.mu.Unlock()
}

func cloneConditionMap(m map[string][]string) map[string][]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][]string, len(m))
	for k, vs := range m {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func actionMatchesRecord(a CustomAction, data map[string]any) bool {
	for field, want := range a.When {
		v := str(data[field])
		if !contains(want, v) {
			return false
		}
	}
	for field, deny := range a.WhenNot {
		v := str(data[field])
		if contains(deny, v) {
			return false
		}
	}
	return true
}

func (p *Panel) applyResourceActions(ctx context.Context, res schema.Resource) schema.Resource {
	p.mu.Lock()
	all := append([]CustomAction(nil), p.actions...)
	p.mu.Unlock()
	for _, a := range all {
		if (a.Dataset != "" && a.Dataset != res.Dataset) || (a.Collection != "" && a.Collection != res.Collection) {
			continue
		}
		res.Actions = append(res.Actions, schema.ResourceAction{
			Name:       a.Name,
			Label:      a.Label,
			Scope:      a.Scope,
			AlsoRow:    a.AlsoRow,
			Tone:       a.Tone,
			Confirm:    a.Confirm,
			Fields:     append([]schema.ActionField(nil), a.Fields...),
			When:       cloneConditionMap(a.When),
			WhenNot:    cloneConditionMap(a.WhenNot),
			FromRecord: a.FromRecord,
			InTrash:    a.InTrash,
		})
	}
	return res
}

func (p *Panel) findAction(dataset, collection, name, scope string) (CustomAction, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.actions {
		matchesScope := a.Scope == scope || (scope == "row" && a.Scope == "bulk" && a.AlsoRow)
		if a.Name == name && matchesScope &&
			(a.Dataset == "" || a.Dataset == dataset) &&
			(a.Collection == "" || a.Collection == collection) {
			return a, true
		}
	}
	return CustomAction{}, false
}

func (p *Panel) handleResourceAction(w http.ResponseWriter, r *http.Request, s meta.Session) {
	p.runCustomAction(w, r, s, "header", "")
}

func (p *Panel) handleRowAction(w http.ResponseWriter, r *http.Request, s meta.Session) {
	p.runCustomAction(w, r, s, "row", r.PathValue("id"))
}

func (p *Panel) handleBulkAction(w http.ResponseWriter, r *http.Request, s meta.Session) {
	p.runCustomAction(w, r, s, "bulk", "")
}

func (p *Panel) loadActionRecord(ctx context.Context, s meta.Session, res schema.Resource, id string, inTrash bool) (domain.Record, error) {
	if inTrash {
		item, err := p.meta.TrashItem(ctx, activeTenantID(ctx), res.Dataset, res.Collection, id)
		if err != nil {
			return domain.Record{}, domain.ErrNotFound
		}
		return domain.Record{ID: item.ID, Version: item.Version, Data: item.Data}, nil
	}
	rec, err := p.svc.GetRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id)
	if err != nil {
		return domain.Record{}, err
	}
	if res.TenantField != "" && str(rec.Data[res.TenantField]) != activeTenantID(ctx) {
		return domain.Record{}, domain.ErrNotFound
	}
	return rec, nil
}

func (p *Panel) runCustomAction(w http.ResponseWriter, r *http.Request, s meta.Session, scope, recordID string) {
	res, err := p.Resource(r.Context(), r.PathValue("dataset"), r.PathValue("collection"))
	if err != nil {
		coreErr(w, err)
		return
	}
	act, ok := p.findAction(res.Dataset, res.Collection, r.PathValue("name"), scope)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "Action not found.")
		return
	}
	if !p.Can(r.Context(), s.Role, res.Key(), act.Grant) {
		writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to run this action.")
		return
	}
	var body struct {
		IDs   []string       `json:"ids"`
		Input map[string]any `json:"input"`
	}
	_ = decodeOptional(r, &body, true)
	if body.Input == nil {
		body.Input = map[string]any{}
	}
	// Strip readonly action fields so browser-sent values never reach the handler.
	sanitizedInput := make(map[string]any, len(body.Input))
	for k, v := range body.Input {
		sanitizedInput[k] = v
	}
	errs := map[string]string{}
	for _, f := range act.Fields {
		if f.Readonly {
			delete(sanitizedInput, f.Name)
			if f.Default != nil {
				sanitizedInput[f.Name] = f.Default
			}
			continue
		}
		if f.Required {
			v, exists := sanitizedInput[f.Name]
			if !exists || v == nil || strings.TrimSpace(str(v)) == "" {
				errs[f.Name] = "required"
			}
		}
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "validation", "message": "Fix the highlighted fields.", "fields": errs}})
		return
	}
	var recPtr *domain.Record
	var ids []string
	var recs []domain.Record
	if scope == "row" {
		rec, err := p.loadActionRecord(r.Context(), s, res, recordID, act.InTrash)
		if err != nil {
			coreErr(w, err)
			return
		}
		if !p.canRecord(r.Context(), s, res, act.Grant, rowOf(rec)) {
			writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to run this action on this record.")
			return
		}
		if !actionMatchesRecord(act, rec.Data) {
			writeErr(w, http.StatusUnprocessableEntity, "action_not_applicable", "This action does not apply to this record.")
			return
		}
		recPtr = &rec
		ids = []string{rec.ID}
		recs = []domain.Record{rec}
	} else if scope == "bulk" {
		if len(body.IDs) == 0 || len(body.IDs) > 500 {
			writeErr(w, http.StatusBadRequest, "bad_request", "Select between 1 and 500 records.")
			return
		}
		ids = make([]string, 0, len(body.IDs))
		recs = make([]domain.Record, 0, len(body.IDs))
		for _, id := range body.IDs {
			rec, err := p.loadActionRecord(r.Context(), s, res, id, act.InTrash)
			if err != nil {
				coreErr(w, err)
				return
			}
			if !p.canRecord(r.Context(), s, res, act.Grant, rowOf(rec)) {
				writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to run this action on record "+id+".")
				return
			}
			if !actionMatchesRecord(act, rec.Data) {
				writeErr(w, http.StatusUnprocessableEntity, "action_not_applicable", "This action does not apply to record "+id+".")
				return
			}
			ids = append(ids, rec.ID)
			recs = append(recs, rec)
		}
		if len(recs) == 1 {
			recPtr = &recs[0]
			recordID = recs[0].ID
		}
	}
	out, err := act.Run(p.TenantContext(r.Context()), ActionRequest{
		Session:    s,
		TenantID:   activeTenantID(r.Context()),
		Dataset:    res.Dataset,
		Collection: res.Collection,
		RecordID:   recordID,
		Record:     recPtr,
		IDs:        ids,
		Records:    recs,
		InTrash:    act.InTrash,
		Input:      sanitizedInput,
	})
	if err != nil {
		if p.classifyRecordError(r.Context(), res.Dataset, res.Collection, err) != nil {
			p.recordErr(w, r, res.Dataset, res.Collection, err)
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, "action_failed", err.Error())
		return
	}
	_ = p.meta.LogActivity(r.Context(), meta.Activity{TenantID: activeTenantID(r.Context()), Actor: s.Username, Action: "action:" + act.Name, Dataset: res.Dataset, Collection: res.Collection, RecordID: recordID})
	if out.Message == "" {
		out.Message = act.Label + " completed."
	}
	writeJSON(w, http.StatusOK, out)
}

// SettingDef describes one tenant-scoped application setting.
type SettingDef struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // "text", "number", "boolean", "select"
	Description string   `json:"description,omitempty"`
	Default     string   `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// AddSetting registers an application setting shown on the Settings screen.
func (p *Panel) AddSetting(def SettingDef) {
	if def.Key == "" {
		return
	}
	if def.Label == "" {
		def.Label = def.Key
	}
	if def.Type == "" {
		def.Type = "text"
	}
	p.mu.Lock()
	p.settings = append(p.settings, def)
	p.mu.Unlock()
}

func (p *Panel) settingDefs() []SettingDef {
	defs := []SettingDef{
		{Key: "site_name", Label: "Site name", Type: "text", Default: p.cfg.Brand},
		{Key: "default_locale", Label: "Default language", Type: "select", Default: "en", Options: []string{"en", "ru"}},
		{Key: "default_timezone", Label: "Default timezone", Type: "text", Default: "UTC"},
		{Key: "items_per_page", Label: "Default page size", Type: "select", Default: "25", Options: []string{"10", "25", "50", "100"}},
		{Key: "maintenance_mode", Label: "Maintenance mode", Type: "boolean", Default: "false"},
	}
	p.mu.Lock()
	defs = append(defs, p.settings...)
	p.mu.Unlock()
	return defs
}

func (p *Panel) handleSettingsGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "*", "roles") {
		writeErr(w, http.StatusForbidden, "forbidden", "Only administrators can manage application settings.")
		return
	}
	saved, err := p.meta.AppSettings(r.Context(), activeTenantID(r.Context()))
	if err != nil {
		coreErr(w, err)
		return
	}
	defs := p.settingDefs()
	values := map[string]string{}
	for _, d := range defs {
		if v, ok := saved[d.Key]; ok {
			values[d.Key] = v
		} else {
			values[d.Key] = d.Default
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"definitions": defs, "values": values})
}

func (p *Panel) handleSettingsPatch(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "*", "roles") {
		writeErr(w, http.StatusForbidden, "forbidden", "Only administrators can manage application settings.")
		return
	}
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid JSON.")
		return
	}
	allowed := map[string]SettingDef{}
	for _, d := range p.settingDefs() {
		allowed[d.Key] = d
	}
	toSave := map[string]string{}
	errs := map[string]string{}
	for k, v := range body.Values {
		def, ok := allowed[k]
		if !ok {
			continue
		}
		if k == "default_timezone" && v != "" {
			if _, err := time.LoadLocation(v); err != nil {
				errs[k] = "invalid_timezone"
				continue
			}
		}
		if def.Type == "select" && len(def.Options) > 0 && v != "" {
			valid := false
			for _, o := range def.Options {
				if o == v {
					valid = true
					break
				}
			}
			if !valid {
				errs[k] = "invalid_option"
				continue
			}
		}
		toSave[k] = v
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "validation", "message": "Fix the highlighted settings.", "fields": errs}})
		return
	}
	if err := p.meta.PutAppSettings(r.Context(), activeTenantID(r.Context()), toSave); err != nil {
		coreErr(w, err)
		return
	}
	_ = p.meta.LogActivity(r.Context(), meta.Activity{TenantID: activeTenantID(r.Context()), Actor: s.Username, Action: "settings.update", Collection: "settings"})
	p.handleSettingsGet(w, r, s)
}
