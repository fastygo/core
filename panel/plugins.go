package panel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
)

func (p *Panel) handleDashboard(w http.ResponseWriter, r *http.Request, s meta.Session) {
	ctx := r.Context()
	rs, err := p.resources(ctx)
	if err != nil {
		coreErr(w, err)
		return
	}
	stats := []map[string]any{}
	days := 14
	series := map[string][]int{}
	labels := []string{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i := days - 1; i >= 0; i-- {
		labels = append(labels, today.AddDate(0, 0, -i).Format("2006-01-02"))
	}
	breakdown := []map[string]any{}
	for _, res := range rs {
		if !p.can(ctx, s.Role, res.Key(), "read") {
			continue
		}
		allRecs, err := p.svc.ListRecords(ctx, p.principal(ctx, s), res.Dataset, res.Collection)
		if err != nil {
			continue
		}
		recs := make([]domain.Record, 0, len(allRecs))
		for _, rec := range allRecs {
			if recordInTenant(ctx, res, rec.Data) {
				recs = append(recs, rec)
			}
		}
		stat := map[string]any{"resource": res, "count": len(recs)}
		for _, f := range res.Fields {
			if f.Type == "money" || f.Name == "amount" {
				sum := 0.0
				for _, rec := range recs {
					if v, ok := num(rec.Data[f.Name]); ok {
						sum += v
					}
				}
				stat["sum"] = sum
				stat["sumField"] = f.Name
				if f.Column == "money" {
					rows := make([]Row, 0, len(recs))
					for _, rec := range recs {
						rows = append(rows, rowOf(rec))
					}
					stat["sumByCurrency"] = currencyTotals(res, rows)[f.Name]
				}
			}
		}
		stats = append(stats, stat)
		counts := make([]int, days)
		for _, rec := range recs {
			d := int(today.Sub(rec.CreatedAt.UTC().Truncate(24*time.Hour)).Hours() / 24)
			if d >= 0 && d < days {
				counts[days-1-d]++
			}
		}
		series[res.Key()] = counts
		if res.TabField != "" {
			groups := map[string]int{}
			for _, rec := range recs {
				groups[str(rec.Data[res.TabField])]++
			}
			keys := make([]string, 0, len(groups))
			for k := range groups {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			items := []map[string]any{}
			for _, k := range keys {
				items = append(items, map[string]any{"value": k, "count": groups[k]})
			}
			breakdown = append(breakdown, map[string]any{"resource": res, "field": res.TabField, "items": items})
		}
	}
	activity, _ := p.meta.RecentActivity(ctx, activeTenantID(ctx), 8)
	activity = p.filterActivity(ctx, s, activity)
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats, "labels": labels, "series": series, "breakdown": breakdown, "activity": activity})
}

func (p *Panel) handleUpload(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.can(r.Context(), s.Role, "media", "create") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot upload files.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "Files are limited to 10 MB.")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Attach a file.")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Could not read the file.")
		return
	}
	up, ok := sanitize.CheckUpload(data)
	if !ok {
		writeErr(w, http.StatusUnsupportedMediaType, "unsupported", "This file type is not allowed.")
		return
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if err := p.putUpload(digest, data); err != nil {
		coreErr(w, err)
		return
	}
	_ = p.meta.PutUploadMeta(r.Context(), meta.UploadMeta{
		TenantID: activeTenantID(r.Context()), Digest: digest, Name: filepath.Base(hdr.Filename), MIME: up.MIME,
		Image: up.Image, Size: len(data), UploadedBy: actor(s),
	})
	writeJSON(w, http.StatusCreated, map[string]any{"digest": digest, "mime": up.MIME, "image": up.Image, "name": filepath.Base(hdr.Filename), "size": len(data), "url": p.cfg.Path + "/api/uploads/" + digest})
}

func (p *Panel) handleUploadGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.can(r.Context(), s.Role, "media", "read") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot read files.")
		return
	}
	digest := r.PathValue("digest")
	if ok, err := p.meta.HasUpload(r.Context(), activeTenantID(r.Context()), digest); err != nil || !ok {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	data, err := p.getUpload(digest)
	if err != nil {
		coreErr(w, err)
		return
	}
	up, ok := sanitize.CheckUpload(data)
	if !ok {
		writeErr(w, http.StatusUnsupportedMediaType, "unsupported", "This file type is not allowed.")
		return
	}
	w.Header().Set("Content-Type", up.MIME)
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}

// Plugin describes one panel plugin.
type Plugin struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Icon      string `json:"icon"`
	SuperOnly bool   `json:"superOnly"`
}

func (p *Panel) plugins() []Plugin {
	all := []Plugin{
		{Name: "queue", Label: "Queue monitor", Icon: "clock"},
		{Name: "health", Label: "System health", Icon: "server"},
		{Name: "logs", Label: "Log viewer", Icon: "file-text"},
		{Name: "backups", Label: "Backups", Icon: "database", SuperOnly: true},
		{Name: "impersonate", Label: "Impersonation", Icon: "view", SuperOnly: true},
		{Name: "calendar", Label: "Calendar", Icon: "calendar-check"},
		{Name: "mcp", Label: "AI assistants", Icon: "sparkles"},
	}
	if p.cfg.Plugins == nil {
		return all
	}
	out := []Plugin{}
	for _, pl := range all {
		if contains(p.cfg.Plugins, pl.Name) {
			out = append(out, pl)
		}
	}
	return out
}

func (p *Panel) pluginList(ctx context.Context, s meta.Session) []Plugin {
	out := []Plugin{}
	for _, pl := range p.plugins() {
		if p.canPlugin(ctx, s.Role, pl.Name) {
			out = append(out, pl)
		}
	}
	return out
}

func (p *Panel) pluginGuard(w http.ResponseWriter, r *http.Request, s meta.Session, name string) bool {
	enabled := false
	for _, pl := range p.plugins() {
		enabled = enabled || pl.Name == name
	}
	if !enabled {
		writeErr(w, http.StatusNotFound, "not_found", "Plugin is not enabled.")
		return false
	}
	if !p.canPlugin(r.Context(), s.Role, name) {
		writeErr(w, http.StatusForbidden, "forbidden", "Your role may not use this plugin.")
		return false
	}
	return true
}

func (p *Panel) registerPluginRoutes(base string) {
	b := base + "/api/plugins/"
	p.api("GET "+b+"queue", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "queue") {
			return
		}
		ds, _ := p.svc.ListDatasets(r.Context(), domain.OfflinePrincipal{})
		dead := []domain.Job{}
		for _, d := range ds {
			if !p.datasetAllowed(r.Context(), d.ID) {
				continue
			}
			jobs, err := p.svc.DeadJobs(r.Context(), p.principal(r.Context(), s), d.ID)
			if err == nil {
				dead = append(dead, jobs...)
			}
		}
		pending := 0
		if q := p.svc.Jobs(); q != nil {
			pending = q.Len()
		}
		writeJSON(w, http.StatusOK, map[string]any{"pending": pending, "failed": dead})
	})
	p.api("POST "+b+"queue/{dataset}/{id}/retry", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "queue") {
			return
		}
		if !p.datasetAllowed(r.Context(), r.PathValue("dataset")) {
			writeErr(w, http.StatusNotFound, "not_found", "Dataset not found.")
			return
		}
		if err := p.svc.RetryDeadJob(r.Context(), p.principal(r.Context(), s), r.PathValue("dataset"), r.PathValue("id")); err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	p.api("GET "+b+"health", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "health") {
			return
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		checks := []map[string]any{}
		add := func(name string, err error, detail string) {
			status := "ok"
			if err != nil {
				status = "fail"
				detail = err.Error()
			}
			checks = append(checks, map[string]any{"name": name, "status": status, "detail": detail})
		}
		_, err := p.svc.ListDatasets(r.Context(), domain.OfflinePrincipal{})
		add("Database", err, "Datasets readable")
		add("Panel store", p.meta.Ping(r.Context()), "Sessions, trash and roles")
		disk := "not configured"
		if p.cfg.DataDir != "" {
			if err := os.MkdirAll(p.cfg.DataDir, 0o750); err != nil {
				add("Disk", err, "")
			} else {
				f, err := os.CreateTemp(p.cfg.DataDir, ".health-*")
				if err == nil {
					f.Close()
					os.Remove(f.Name())
				}
				add("Disk", err, "Data directory writable")
			}
		} else {
			checks = append(checks, map[string]any{"name": "Disk", "status": "warn", "detail": disk})
		}
		prod := "development mode: test login enabled"
		status := "warn"
		if !p.cfg.Dev {
			prod = "production mode: test login disabled"
			status = "ok"
		}
		checks = append(checks, map[string]any{"name": "Production settings", "status": status, "detail": prod})
		writeJSON(w, http.StatusOK, map[string]any{
			"checks": checks,
			"memory": ms.Alloc, "uptime": int(time.Since(p.started).Seconds()),
			"go": runtime.Version(), "version": p.cfg.Version, "goroutines": runtime.NumGoroutine(),
		})
	})
	p.api("GET "+b+"logs", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "logs") {
			return
		}
		_ = p.meta.PruneLogs(r.Context(), 14*24*time.Hour)
		items, err := p.meta.Logs(r.Context(), activeTenantID(r.Context()), r.URL.Query().Get("level"), r.URL.Query().Get("q"), 200)
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"logs": items})
	})
	p.api("GET "+b+"backups", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "backups") {
			return
		}
		items, err := p.meta.Backups(r.Context(), activeTenantID(r.Context()))
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"backups": items})
	})
	p.api("POST "+b+"backups", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "backups") {
			return
		}
		bk, err := p.CreateBackup(r.Context(), "manual")
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, bk)
	})
	p.api("GET "+b+"backups/{name}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "backups") {
			return
		}
		name := filepath.Base(r.PathValue("name"))
		if ok, err := p.meta.HasBackup(r.Context(), activeTenantID(r.Context()), name); err != nil || !ok {
			writeErr(w, http.StatusNotFound, "not_found", "Backup not found.")
			return
		}
		data, err := p.backupData(name)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not_found", "Backup not found.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		_, _ = w.Write(data)
	})
	p.api("DELETE "+b+"backups/{name}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "backups") {
			return
		}
		name := filepath.Base(r.PathValue("name"))
		if err := p.meta.DeleteBackup(r.Context(), activeTenantID(r.Context()), name); err != nil {
			coreErr(w, err)
			return
		}
		p.mu.Lock()
		delete(p.backups, name)
		p.mu.Unlock()
		if p.cfg.DataDir != "" {
			_ = os.Remove(filepath.Join(p.cfg.DataDir, "backups", name))
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	p.api("GET "+b+"impersonate", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "impersonate") {
			return
		}
		users, _ := p.meta.Users(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"users": users})
	})
	p.api("POST "+b+"impersonate", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "impersonate") {
			return
		}
		var body struct {
			Username string `json:"username"`
		}
		if err := decode(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
			return
		}
		role, err := p.meta.UserRole(r.Context(), body.Username)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not_found", "Unknown user.")
			return
		}
		s.Impersonator = s.Username
		s.Username = body.Username
		s.Name = body.Username
		s.Role = role
		if err := p.meta.PutSession(r.Context(), s); err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p.me(r.Context(), s))
	})
	p.api("POST "+b+"impersonate/leave", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if s.Impersonator == "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "Not impersonating.")
			return
		}
		s.Username = s.Impersonator
		s.Name = s.Impersonator
		s.Role = "admin"
		if role, err := p.meta.UserRole(r.Context(), s.Username); err == nil {
			s.Role = role
		}
		s.Impersonator = ""
		if err := p.meta.PutSession(r.Context(), s); err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p.me(r.Context(), s))
	})
	p.api("GET "+b+"calendar", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "calendar") {
			return
		}
		month := r.URL.Query().Get("month")
		if month == "" {
			month = time.Now().UTC().Format("2006-01")
		}
		rs, _ := p.resources(r.Context())
		events := []map[string]any{}
		sources := []map[string]any{}
		for _, res := range rs {
			if !p.can(r.Context(), s.Role, res.Key(), "read") {
				continue
			}
			dateFields := []string{}
			for _, f := range res.Fields {
				if f.Type == "date" || f.Type == "datetime" || f.Type == "timestamp" || strings.HasSuffix(f.Name, "At") {
					dateFields = append(dateFields, f.Name)
				}
			}
			if len(dateFields) == 0 {
				continue
			}
			sources = append(sources, map[string]any{"resource": res, "fields": dateFields})
			want := r.URL.Query().Get("resource")
			if want != "" && want != res.Key() {
				continue
			}
			field := dateFields[0]
			if f := r.URL.Query().Get("field"); f != "" && contains(dateFields, f) {
				field = f
			}
			recs, err := p.svc.ListRecords(r.Context(), p.principal(r.Context(), s), res.Dataset, res.Collection)
			if err != nil {
				continue
			}
			for _, rec := range recs {
				if !recordInTenant(r.Context(), res, rec.Data) {
					continue
				}
				v := str(rec.Data[field])
				if v == "" && (field == "createdAt") {
					v = rec.CreatedAt.Format(time.RFC3339)
				}
				if !strings.HasPrefix(v, month) {
					continue
				}
				label := str(rec.Data[res.TitleField])
				if label == "" {
					label = rec.ID
				}
				events = append(events, map[string]any{"id": rec.ID, "date": v, "label": label, "resource": res.Key()})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"month": month, "events": events, "sources": sources})
	})
	p.api("GET "+b+"mcp", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "mcp") {
			return
		}
		rs, _ := p.resources(r.Context())
		keys := []string{}
		for _, res := range rs {
			keys = append(keys, res.Key())
		}
		tools := []string{}
		for _, t := range p.svc.ModuleMCPTools() {
			tools = append(tools, t.Name)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"endpoint": "/mcp", "transport": "JSON-RPC 2.0", "resources": keys, "moduleTools": tools,
			"note": "Assistants reach records over the core MCP endpoint with a bearer credential; dataset grants and PII rules apply, and writes need records.write.",
		})
	})
}

// CreateBackup exports the active tenant's dataset snapshots into one JSON file and keeps the newest seven per tenant.
func (p *Panel) CreateBackup(ctx context.Context, kind string) (meta.Backup, error) {
	tid := activeTenantID(ctx)
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		return meta.Backup{}, err
	}
	out := map[string]any{"tenant": tid, "createdAt": time.Now().UTC().Format(time.RFC3339), "datasets": map[string]any{}}
	sc := tenantOf(ctx)
	for _, d := range ds {
		if !p.datasetAllowed(ctx, d.ID) {
			continue
		}
		if sc != nil && sc.column != "" {
			// When a shared dataset is split by column, export only records belonging to the active tenant.
			rs, err := p.resources(ctx)
			if err != nil {
				return meta.Backup{}, err
			}
			cols := map[string][]Row{}
			for _, res := range rs {
				if res.Dataset != d.ID {
					continue
				}
				recs, err := p.svc.ListRecords(ctx, domain.OfflinePrincipal{}, res.Dataset, res.Collection)
				if err != nil {
					return meta.Backup{}, err
				}
				filtered := []Row{}
				for _, rec := range recs {
					if recordInTenant(ctx, res, rec.Data) {
						filtered = append(filtered, rowOf(rec))
					}
				}
				cols[res.Collection] = filtered
			}
			out["datasets"].(map[string]any)[d.ID] = cols
			continue
		}
		snap, err := p.svc.ExportSnapshot(ctx, domain.OfflinePrincipal{}, d.ID, 0)
		if err != nil {
			return meta.Backup{}, err
		}
		out["datasets"].(map[string]any)[d.ID] = snap
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return meta.Backup{}, err
	}
	name := "backup-" + time.Now().UTC().Format("20060102-150405") + "-" + randomToken(4) + ".json"
	if p.cfg.DataDir != "" {
		dir := filepath.Join(p.cfg.DataDir, "backups")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return meta.Backup{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o640); err != nil {
			return meta.Backup{}, err
		}
	}
	p.mu.Lock()
	p.backups[name] = data
	p.mu.Unlock()
	bk := meta.Backup{TenantID: tid, Name: name, CreatedAt: time.Now().UTC(), Size: int64(len(data)), Kind: kind}
	if err := p.meta.PutBackup(ctx, bk); err != nil {
		return bk, err
	}
	list, _ := p.meta.Backups(ctx, tid)
	for i := 7; i < len(list); i++ {
		_ = p.meta.DeleteBackup(ctx, tid, list[i].Name)
		if p.cfg.DataDir != "" {
			_ = os.Remove(filepath.Join(p.cfg.DataDir, "backups", list[i].Name))
		}
	}
	return bk, nil
}

func (p *Panel) backupData(name string) ([]byte, error) {
	p.mu.Lock()
	data, ok := p.backups[name]
	p.mu.Unlock()
	if ok {
		return data, nil
	}
	if p.cfg.DataDir != "" {
		return os.ReadFile(filepath.Join(p.cfg.DataDir, "backups", name))
	}
	return nil, os.ErrNotExist
}

var _ = sha256.Size
var _ = hex.EncodeToString

// Uploads are content-addressed files in the data directory (or memory when none is set).
func (p *Panel) putUpload(digest string, data []byte) error {
	if p.cfg.DataDir != "" {
		dir := filepath.Join(p.cfg.DataDir, "uploads")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, digest), data, 0o640)
	}
	p.mu.Lock()
	p.backups["upload:"+digest] = data
	p.mu.Unlock()
	return nil
}

func (p *Panel) getUpload(digest string) ([]byte, error) {
	if _, err := hex.DecodeString(digest); err != nil || len(digest) != 64 {
		return nil, os.ErrNotExist
	}
	if p.cfg.DataDir != "" {
		return os.ReadFile(filepath.Join(p.cfg.DataDir, "uploads", digest))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	data, ok := p.backups["upload:"+digest]
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}
