package panel

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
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
	pl.Handler.ServeHTTP(w, r)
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
	writeJSON(w, http.StatusOK, map[string]any{"profile": prof, "role": s.Role, "provider": s.Provider})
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
	loc := strings.TrimSpace(body.Locale)
	if loc != "ru" && loc != "en" {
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
	_ = p.meta.PutSession(r.Context(), s)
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
