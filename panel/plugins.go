package panel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	"github.com/fastygo/server/pkg/ports"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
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
		if !p.Can(ctx, s.Role, res.Key(), "read") {
			continue
		}
		allRecs, err := p.svc.ListRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection)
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

// Plugin describes one panel plugin.
type Plugin struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Icon      string `json:"icon"`
	SuperOnly bool   `json:"superOnly"`
	AdminOnly bool   `json:"adminOnly,omitempty"`
	External  bool   `json:"external,omitempty"`
}

func (p *Panel) plugins() []Plugin {
	all := []Plugin{
		{Name: "queue", Label: "Queue monitor", Icon: "clock", SuperOnly: true},
		{Name: "health", Label: "System health", Icon: "server", SuperOnly: true},
		{Name: "logs", Label: "Log viewer", Icon: "file-text", SuperOnly: true},
		{Name: "backups", Label: "Backups", Icon: "database", AdminOnly: true},
		{Name: "impersonate", Label: "Impersonation", Icon: "view", AdminOnly: true},
		{Name: "calendar", Label: "Calendar", Icon: "calendar-check"},
		{Name: "mcp", Label: "AI assistants", Icon: "sparkles"},
	}
	if p.cfg.Plugins != nil {
		out := []Plugin{}
		for _, pl := range all {
			if contains(p.cfg.Plugins, pl.Name) {
				out = append(out, pl)
			}
		}
		all = out
	}
	p.mu.Lock()
	names := make([]string, 0, len(p.extPlugins))
	for name := range p.extPlugins {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ep := p.extPlugins[name]
		all = append(all, Plugin{Name: ep.Name, Label: ep.Label, Icon: ep.Icon, SuperOnly: ep.SuperOnly, External: true})
	}
	p.mu.Unlock()
	return all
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
		running, delayed, runs, dismissed := p.queueSnapshot()
		ds, _ := p.svc.ListDatasets(r.Context(), domain.OfflinePrincipal{})
		dead := []domain.Job{}
		liveDead := map[string]bool{}
		checkedDead := map[string]bool{}
		for _, d := range ds {
			if !p.datasetAllowed(r.Context(), d.ID) {
				continue
			}
			jobs, err := p.svc.DeadJobs(r.Context(), p.Principal(r.Context(), s), d.ID)
			if err != nil {
				continue
			}
			checkedDead[d.ID] = true
			for _, j := range jobs {
				key := d.ID + "/" + j.ID
				liveDead[key] = true
				if !dismissed[key] {
					dead = append(dead, j)
				}
			}
		}
		p.pruneDismissedDead(liveDead, checkedDead)
		pending := 0
		if q := p.svc.Jobs(); q != nil {
			pending = q.Len()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"pending":   pending,
			"running":   running,
			"delayed":   delayed,
			"failed":    dead,
			"scheduler": runs,
		})
	})
	p.api("POST "+b+"queue/{dataset}/{id}/retry", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "queue") {
			return
		}
		if !p.datasetAllowed(r.Context(), r.PathValue("dataset")) {
			writeErr(w, http.StatusNotFound, "not_found", "Dataset not found.")
			return
		}
		if err := p.svc.RetryDeadJob(r.Context(), p.Principal(r.Context(), s), r.PathValue("dataset"), r.PathValue("id")); err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	p.api("POST "+b+"queue/retry-all", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "queue") {
			return
		}
		var body struct {
			Jobs []struct {
				Dataset string `json:"dataset"`
				ID      string `json:"id"`
			} `json:"jobs"`
		}
		_ = decodeOptional(r, &body, true)
		retried, failed := 0, 0
		if len(body.Jobs) > 0 {
			for _, item := range body.Jobs {
				if !p.datasetAllowed(r.Context(), item.Dataset) {
					failed++
					continue
				}
				if err := p.svc.RetryDeadJob(r.Context(), p.Principal(r.Context(), s), item.Dataset, item.ID); err != nil {
					failed++
				} else {
					retried++
				}
			}
		} else {
			_, _, _, dismissed := p.queueSnapshot()
			ds, _ := p.svc.ListDatasets(r.Context(), domain.OfflinePrincipal{})
			for _, d := range ds {
				if !p.datasetAllowed(r.Context(), d.ID) {
					continue
				}
				jobs, _ := p.svc.DeadJobs(r.Context(), p.Principal(r.Context(), s), d.ID)
				for _, j := range jobs {
					if dismissed[d.ID+"/"+j.ID] {
						continue
					}
					if err := p.svc.RetryDeadJob(r.Context(), p.Principal(r.Context(), s), d.ID, j.ID); err != nil {
						failed++
					} else {
						retried++
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]int{"retried": retried, "failed": failed})
	})
	p.api("DELETE "+b+"queue/{dataset}/{id}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "queue") {
			return
		}
		ds := r.PathValue("dataset")
		id := r.PathValue("id")
		if !p.datasetAllowed(r.Context(), ds) {
			writeErr(w, http.StatusNotFound, "not_found", "Dataset not found.")
			return
		}
		p.mu.Lock()
		if p.dismissedDead == nil {
			p.dismissedDead = map[string]bool{}
		}
		p.dismissedDead[ds+"/"+id] = true
		delete(p.delayedJobs, id)
		p.mu.Unlock()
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
		if p.cfg.CacheCheck != nil {
			add("Cache", p.cfg.CacheCheck(r.Context()), "Cache reachable")
		} else {
			checks = append(checks, map[string]any{"name": "Cache", "status": "ok", "detail": "In-memory cache healthy"})
		}
		runningJobs, delayedJobs, schedRuns, _ := p.queueSnapshot()
		pendingJobs := 0
		if q := p.svc.Jobs(); q != nil {
			pendingJobs = q.Len()
		}
		checks = append(checks, map[string]any{
			"name":   "Queue",
			"status": "ok",
			"detail": fmt.Sprintf("%d pending, %d running, %d delayed", pendingJobs, len(runningJobs), len(delayedJobs)),
		})
		schedStatus := "ok"
		schedDetail := "No scheduled tasks recorded yet"
		if len(schedRuns) > 0 {
			last := schedRuns[len(schedRuns)-1]
			schedDetail = fmt.Sprintf("Last run %s (%s) at %s", last.Name, last.Status, last.RanAt.Format(time.RFC3339))
			if last.Status == "fail" {
				schedStatus = "fail"
			}
		}
		checks = append(checks, map[string]any{"name": "Scheduler", "status": schedStatus, "detail": schedDetail})
		health := map[string]any{
			"checks": checks,
			"memory": ms.Alloc, "uptime": int(time.Since(p.started).Seconds()),
			"go": runtime.Version(), "version": p.cfg.Version, "goroutines": runtime.NumGoroutine(),
		}
		if IsOps(s.Role) {
			if p.cfg.OpsHolders != nil {
				n, err := p.cfg.OpsHolders(r.Context())
				if err != nil {
					coreErr(w, err)
					return
				}
				health["ops_holders"] = n
			} else {
				users, err := p.meta.Users(r.Context())
				if err != nil {
					coreErr(w, err)
					return
				}
				n := 0
				for _, u := range users {
					if IsOps(u["role"]) {
						n++
					}
				}
				health["ops_holders"] = n
			}
		}
		writeJSON(w, http.StatusOK, health)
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
		if err := p.syncDiskBackups(r.Context()); err != nil {
			coreErr(w, err)
			return
		}
		items, err := p.meta.Backups(r.Context(), activeTenantID(r.Context()))
		if err != nil {
			coreErr(w, err)
			return
		}
		p.mu.Lock()
		sched := p.backupSchedule
		p.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"backups": items, "schedule": sched, "remote": p.cfg.RemoteBackups != nil})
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
			_ = p.syncDiskBackups(r.Context())
			if ok2, err2 := p.meta.HasBackup(r.Context(), activeTenantID(r.Context()), name); err2 != nil || !ok2 {
				writeErr(w, http.StatusNotFound, "not_found", "Backup not found.")
				return
			}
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
	p.api("POST "+b+"backups/{name}/restore", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "backups") {
			return
		}
		report, err := p.RestoreBackupReport(r.Context(), r.PathValue("name"))
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mismatches": report.Mismatches})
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
		_ = p.cfg.Backups.Delete(r.Context(), "backups/"+name)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	p.api("GET "+b+"impersonate", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "impersonate") {
			return
		}
		users := p.visibleUsersFor(r.Context(), s)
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
		if !IsOps(s.Role) {
			if IsOps(role) {
				writeErr(w, http.StatusForbidden, "forbidden", "You may not impersonate a platform operator.")
				return
			}
			emails := p.userEmailMap(r.Context())
			email := emails[strings.ToLower(strings.TrimSpace(body.Username))]
			if !p.userBelongsToTenant(r.Context(), body.Username, email, role, activeTenantID(r.Context())) {
				writeErr(w, http.StatusForbidden, "forbidden", "You may only impersonate users in your active organization.")
				return
			}
		}
		sess := fgauth.Session(r.Context())
		if sess == nil {
			writeErr(w, http.StatusInternalServerError, "no_session", "Session unavailable.")
			return
		}
		s.Impersonator = s.Username
		s.Username = body.Username
		s.Name = body.Username
		s.Role = role
		sess.Put("panel.impersonator", s.Impersonator)
		sess.Put("panel.impersonate_user", s.Username)
		sess.Put("panel.impersonate_role", s.Role)
		fgauth.ClearPasswordConfirmation(r.Context())
		writeJSON(w, http.StatusOK, p.me(r.Context(), s))
	})
	p.api("POST "+b+"impersonate/leave", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if s.Impersonator == "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "Not impersonating.")
			return
		}
		s.Username = s.Impersonator
		s.Name = s.Impersonator
		s.Role = ""
		if role, err := p.meta.UserRole(r.Context(), s.Username); err == nil && role != "" {
			s.Role = role
		}
		s.Impersonator = ""
		if sess := fgauth.Session(r.Context()); sess != nil {
			sess.Forget("panel.impersonator")
			sess.Forget("panel.impersonate_user")
			sess.Forget("panel.impersonate_role")
		}
		fgauth.ClearPasswordConfirmation(r.Context())
		writeJSON(w, http.StatusOK, p.me(r.Context(), s))
	})
	p.api("GET "+b+"calendar", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.pluginGuard(w, r, s, "calendar") {
			return
		}
		tzName := strings.TrimSpace(r.URL.Query().Get("tz"))
		if tzName == "" {
			if prof, err := p.meta.GetProfile(r.Context(), s.Username); err == nil && prof.Timezone != "" {
				tzName = prof.Timezone
			}
		}
		loc := time.UTC
		if tzName != "" {
			if loaded, err := time.LoadLocation(tzName); err == nil {
				loc = loaded
			} else {
				tzName = "UTC"
			}
		} else {
			tzName = "UTC"
		}
		month := r.URL.Query().Get("month")
		if month == "" {
			month = time.Now().In(loc).Format("2006-01")
		}
		monthStart, err := time.ParseInLocation("2006-01", month, loc)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Invalid month (expected YYYY-MM).")
			return
		}
		monthEnd := monthStart.AddDate(0, 1, 0)
		rangeFrom := monthStart.AddDate(0, 0, -1).Format("2006-01-02")
		rangeTo := monthEnd.AddDate(0, 0, 1).Format("2006-01-02")
		parseCalTime := func(raw string) (time.Time, bool) {
			if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
				return t.In(loc), true
			}
			if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
				return t, true
			}
			if len(raw) >= 10 {
				if t, err := time.ParseInLocation("2006-01-02", raw[:10], loc); err == nil {
					return t, true
				}
			}
			return time.Time{}, false
		}
		rs, _ := p.resources(r.Context())
		events := []map[string]any{}
		sources := []map[string]any{}
		for _, res := range rs {
			if !p.Can(r.Context(), s.Role, res.Key(), "read") {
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
			endField := r.URL.Query().Get("endField")
			if endField == "" {
				for _, cand := range []string{"endAt", "endsAt", "endDate", "endsOn"} {
					if cand != field && contains(dateFields, cand) {
						endField = cand
						break
					}
				}
			}
			sq := domain.ListQuery{}
			if res.TenantField != "" {
				sq.Filters = append(sq.Filters, domain.Eq{Field: res.TenantField, Value: activeTenantID(r.Context())})
			}
			if endField != "" {
				sq.Predicates = append(sq.Predicates,
					domain.Filter{Op: "range", Field: field, To: &rangeTo},
					domain.Filter{Op: "range", Field: endField, From: &rangeFrom},
				)
			} else {
				sq.Predicates = append(sq.Predicates, domain.Filter{Op: "range", Field: field, From: &rangeFrom, To: &rangeTo})
			}
			_ = p.svc.StreamRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, sq, func(rec domain.Record) error {
				if !recordInTenant(r.Context(), res, rec.Data) || !p.canRecord(r.Context(), s, res, "read", rowOf(rec)) {
					return nil
				}
				v := str(rec.Data[field])
				if v == "" && field == "createdAt" {
					v = rec.CreatedAt.Format(time.RFC3339)
				}
				startT, ok := parseCalTime(v)
				if !ok {
					return nil
				}
				endT := startT
				endRaw := ""
				if endField != "" {
					endRaw = str(rec.Data[endField])
					if et, ok := parseCalTime(endRaw); ok && !et.Before(startT) {
						endT = et
					}
				}
				curDay := time.Date(startT.Year(), startT.Month(), startT.Day(), 0, 0, 0, 0, loc)
				lastDay := time.Date(endT.Year(), endT.Month(), endT.Day(), 0, 0, 0, 0, loc)
				if lastDay.Before(monthStart) || !curDay.Before(monthEnd) {
					return nil
				}
				if curDay.Before(monthStart) {
					curDay = monthStart
				}
				days := []string{}
				for !curDay.After(lastDay) && curDay.Before(monthEnd) {
					days = append(days, curDay.Format("2006-01-02"))
					curDay = curDay.AddDate(0, 0, 1)
				}
				if len(days) == 0 {
					return nil
				}
				label := str(rec.Data[res.TitleField])
				if label == "" {
					label = rec.ID
				}
				ev := map[string]any{
					"id":        rec.ID,
					"date":      v,
					"localDate": days[0],
					"days":      days,
					"label":     label,
					"resource":  res.Key(),
				}
				if endRaw != "" {
					ev["endDate"] = endRaw
				}
				events = append(events, ev)
				return nil
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"month": month, "timezone": tzName, "events": events, "sources": sources})
	})
	p.api("GET "+b+"mcp/keys", p.handleMCPKeysList)
	p.api("POST "+b+"mcp/keys", p.handleMCPKeyCreate)
	p.api("DELETE "+b+"mcp/keys/{id}", p.handleMCPKeyRevoke)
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

// CreateBackup exports the active tenant's dataset snapshots, panel metadata and media uploads
// into one self-describing JSON file and keeps the newest seven per tenant.
func (p *Panel) CreateBackup(ctx context.Context, kind string) (meta.Backup, error) {
	tid := activeTenantID(ctx)
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		return meta.Backup{}, err
	}
	datasets := map[string]json.RawMessage{}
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
				if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
					return meta.Backup{}, err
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
			raw, err := json.Marshal(cols)
			if err != nil {
				return meta.Backup{}, err
			}
			datasets[d.ID] = raw
			continue
		}
		snap, err := p.svc.ExportSnapshot(ctx, domain.OfflinePrincipal{}, d.ID, 0)
		if err != nil {
			return meta.Backup{}, err
		}
		raw, err := json.Marshal(snap)
		if err != nil {
			return meta.Backup{}, err
		}
		datasets[d.ID] = raw
	}

	// Panel metadata and upload bytes are part of the backup.
	roles, err := p.meta.Roles(ctx)
	if err != nil {
		return meta.Backup{}, err
	}
	users, err := p.meta.Users(ctx)
	if err != nil {
		return meta.Backup{}, err
	}
	profiles, err := p.meta.Profiles(ctx)
	if err != nil {
		return meta.Backup{}, err
	}
	roles, users, profiles, err = p.scopeBackupIdentity(ctx, tid, roles, users, profiles)
	if err != nil {
		return meta.Backup{}, err
	}
	acts, err := p.meta.RecentActivity(ctx, tid, 10000)
	if err != nil {
		return meta.Backup{}, err
	}
	views, err := p.meta.AllViews(ctx, tid)
	if err != nil {
		return meta.Backup{}, err
	}
	notes, err := p.meta.AllNotifications(ctx, tid)
	if err != nil {
		return meta.Backup{}, err
	}
	appSettings, err := p.meta.AppSettings(ctx, tid)
	if err != nil {
		return meta.Backup{}, err
	}

	uploads, err := p.exportTenantUploads(ctx, tid)
	if err != nil {
		return meta.Backup{}, err
	}

	now := time.Now().UTC()
	payload := backupPayload{
		Version:   backupFormatVersion,
		Tenant:    tid,
		CreatedAt: now.Format(time.RFC3339),
		Datasets:  datasets,
		Panel: backupPanel{
			Roles:         roles,
			Users:         users,
			Activity:      acts,
			Uploads:       uploads,
			Views:         views,
			Notifications: notes,
			Profiles:      profiles,
			AppSettings:   appSettings,
		},
	}
	sum, err := backupChecksum(payload)
	if err != nil {
		return meta.Backup{}, err
	}
	data, err := json.MarshalIndent(backupFile{backupPayload: payload, SHA256: sum}, "", "  ")
	if err != nil {
		return meta.Backup{}, err
	}
	name := "backup-" + now.Format("20060102-150405") + "-" + randomToken(4) + ".json"
	if err := p.cfg.Backups.Put(ctx, "backups/"+name, data); err != nil {
		return meta.Backup{}, err
	}
	if p.cfg.RemoteBackups != nil {
		if err := p.cfg.RemoteBackups.Put(ctx, "backups/"+name, data); err != nil {
			return meta.Backup{}, fmt.Errorf("remote backup upload: %w", err)
		}
	}
	bk := meta.Backup{TenantID: tid, Name: name, CreatedAt: now, Size: int64(len(data)), Kind: kind}
	_ = p.ScrubHistoryPII(ctx)
	if err := p.meta.PutBackup(ctx, bk); err != nil {
		return bk, err
	}
	_ = p.PruneBackups(ctx)
	return bk, nil
}

func (p *Panel) exportTenantUploads(ctx context.Context, tid string) ([]backupUpload, error) {
	uploads := []backupUpload{}
	seen := map[string]bool{}
	readBlob := func(digest string) (string, error) {
		if p.cfg.Media == nil || digest == "" {
			return "", nil
		}
		cleanDigest := strings.TrimPrefix(digest, blobPrefix)
		if bs, ok := p.cfg.Media.(ports.BlobStreamStore); ok {
			rc, err := bs.OpenBlob(ctx, blobPrefix+cleanDigest)
			if err != nil {
				rc, err = bs.OpenBlob(ctx, cleanDigest)
			}
			if err != nil {
				return "", err
			}
			defer rc.Close()
			var sb strings.Builder
			enc := base64.NewEncoder(base64.StdEncoding, &sb)
			if _, err := io.Copy(enc, rc); err != nil {
				_ = enc.Close()
				return "", err
			}
			if err := enc.Close(); err != nil {
				return "", err
			}
			return sb.String(), nil
		}
		b, err := p.cfg.Media.GetBlob(ctx, blobPrefix+cleanDigest)
		if err != nil {
			b, err = p.cfg.Media.GetBlob(ctx, cleanDigest)
		}
		if err != nil {
			return "", err
		}
		return base64.StdEncoding.EncodeToString(b), nil
	}
	if p.svc != nil {
		recs, err := p.mediaRecords(ctx)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		for _, rec := range recs {
			if str(rec.Data["tenant"]) != tid {
				continue
			}
			digest := strings.TrimPrefix(str(rec.Data["digest"]), blobPrefix)
			if digest == "" || seen[digest] {
				continue
			}
			seen[digest] = true
			encoded, err := readBlob(digest)
			if err != nil {
				return nil, fmt.Errorf("backup media %s: %w", digest, err)
			}
			created := str(rec.Data["createdAt"])
			if created == "" {
				created = str(rec.Data["uploadedAt"])
			}
			uploads = append(uploads, backupUpload{
				Digest:     digest,
				Name:       str(rec.Data["filename"]),
				MIME:       str(rec.Data["mime"]),
				Image:      truthy(rec.Data["image"]),
				Size:       int(mediaNum(rec.Data["size"])),
				Alt:        str(rec.Data["alt"]),
				Trashed:    truthy(rec.Data["trashed"]),
				UploadedBy: str(rec.Data["uploadedBy"]),
				CreatedAt:  created,
				UpdatedAt:  str(rec.Data["updatedAt"]),
				Data:       encoded,
			})
		}
	}
	if ups, err := p.meta.ListUploads(ctx, tid); err == nil {
		for _, u := range ups {
			digest := strings.TrimPrefix(u.Digest, blobPrefix)
			if digest == "" || seen[digest] {
				continue
			}
			seen[digest] = true
			encoded, err := readBlob(digest)
			if err != nil {
				return nil, fmt.Errorf("backup legacy upload %s: %w", digest, err)
			}
			uploads = append(uploads, backupUpload{
				Digest:     digest,
				Name:       u.Name,
				MIME:       u.MIME,
				Image:      u.Image,
				Size:       u.Size,
				UploadedBy: u.UploadedBy,
				CreatedAt:  u.CreatedAt.UTC().Format(time.RFC3339),
				Data:       encoded,
			})
		}
	}
	return uploads, nil
}

// PruneBackups deletes backups older than BackupRetentionDays (when positive) and keeps at most
// BackupRetentionCount (default 7) newest backups for the active tenant.
func (p *Panel) PruneBackups(ctx context.Context) error {
	tid := activeTenantID(ctx)
	list, err := p.meta.Backups(ctx, tid)
	if err != nil {
		return err
	}
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	limit := p.cfg.BackupRetentionCount
	if limit <= 0 {
		limit = 7
	}
	cutoff := time.Time{}
	if p.cfg.BackupRetentionDays > 0 {
		cutoff = time.Now().UTC().AddDate(0, 0, -p.cfg.BackupRetentionDays)
	}
	kept := 0
	for _, item := range list {
		expired := !cutoff.IsZero() && item.CreatedAt.Before(cutoff)
		if expired || kept >= limit {
			_ = p.meta.DeleteBackup(ctx, tid, item.Name)
			_ = p.cfg.Backups.Delete(ctx, "backups/"+item.Name)
			continue
		}
		kept++
	}
	return nil
}

func (p *Panel) backupData(name string) ([]byte, error) {
	return p.cfg.Backups.Get(context.Background(), "backups/"+name)
}
