package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	fgauth "github.com/fastygo/auth"
	lgauth "go.laravel.com/auth"

	"github.com/fastygo/core/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/storage"
)

// QueueJob represents a running or delayed job visible in the queue monitor.
type QueueJob struct {
	ID        string    `json:"id"`
	Dataset   string    `json:"dataset"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"` // "running" or "delayed"
	StartedAt time.Time `json:"startedAt,omitempty"`
	RunAt     time.Time `json:"runAt,omitempty"`
}

// ScheduledRun records one execution of a scheduled task for the queue monitor and health checks.
type ScheduledRun struct {
	Name       string    `json:"name"`
	Status     string    `json:"status"` // "ok" or "fail"
	Detail     string    `json:"detail,omitempty"`
	RanAt      time.Time `json:"ranAt"`
	DurationMs int64     `json:"durationMs"`
}

// TrackRunningJob marks a job as running in the queue monitor and returns a done callback.
func (p *Panel) TrackRunningJob(id, dataset, kind string) func() {
	p.mu.Lock()
	if p.runningJobs == nil {
		p.runningJobs = map[string]QueueJob{}
	}
	p.runningJobs[id] = QueueJob{ID: id, Dataset: dataset, Kind: kind, State: "running", StartedAt: time.Now().UTC()}
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.runningJobs, id)
		p.mu.Unlock()
	}
}

// ScheduleDelayedJob registers a delayed job for visibility in the queue monitor.
func (p *Panel) ScheduleDelayedJob(id, dataset, kind string, runAt time.Time) {
	p.mu.Lock()
	if p.delayedJobs == nil {
		p.delayedJobs = map[string]QueueJob{}
	}
	p.delayedJobs[id] = QueueJob{ID: id, Dataset: dataset, Kind: kind, State: "delayed", RunAt: runAt.UTC()}
	p.mu.Unlock()
}

// RemoveDelayedJob removes a delayed job from the queue monitor.
func (p *Panel) RemoveDelayedJob(id string) {
	p.mu.Lock()
	delete(p.delayedJobs, id)
	p.mu.Unlock()
}

// RecordScheduledRun appends an entry to the scheduler history (capped at 100 entries).
func (p *Panel) RecordScheduledRun(name, status, detail string, dur time.Duration) {
	p.mu.Lock()
	p.schedulerRuns = append(p.schedulerRuns, ScheduledRun{
		Name:       name,
		Status:     status,
		Detail:     detail,
		RanAt:      time.Now().UTC(),
		DurationMs: dur.Milliseconds(),
	})
	if len(p.schedulerRuns) > 100 {
		p.schedulerRuns = p.schedulerRuns[len(p.schedulerRuns)-100:]
	}
	p.mu.Unlock()
}

func (p *Panel) queueSnapshot() (running, delayed []QueueJob, runs []ScheduledRun, dismissed map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	running = make([]QueueJob, 0, len(p.runningJobs))
	for _, j := range p.runningJobs {
		running = append(running, j)
	}
	delayed = make([]QueueJob, 0, len(p.delayedJobs))
	for _, j := range p.delayedJobs {
		delayed = append(delayed, j)
	}
	runs = append([]ScheduledRun(nil), p.schedulerRuns...)
	dismissed = make(map[string]bool, len(p.dismissedDead))
	for k, v := range p.dismissedDead {
		dismissed[k] = v
	}
	return running, delayed, runs, dismissed
}

// BackupStorage is the remote storage adapter interface for backups (satisfied by storage.Store).
type BackupStorage = storage.Blobs

func parseDailyHHMM(hhmm string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid daily schedule %q (expected HH:MM)", hhmm)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid daily schedule %q (expected 00:00..23:59)", hhmm)
	}
	return h, m, nil
}

func nextDailyRun(now time.Time, hour, min int) time.Time {
	u := now.UTC()
	next := time.Date(u.Year(), u.Month(), u.Day(), hour, min, 0, 0, time.UTC)
	if !next.After(u) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// StartBackupScheduler starts a daily UTC backup loop at "HH:MM" until ctx is canceled.
func (p *Panel) StartBackupScheduler(ctx context.Context, hhmm string) error {
	h, m, err := parseDailyHHMM(hhmm)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.backupSchedule = fmt.Sprintf("%02d:%02d", h, m)
	p.mu.Unlock()

	go func() {
		for {
			next := nextDailyRun(time.Now(), h, m)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				start := time.Now()
				bk, err := p.CreateBackup(ctx, "scheduled")
				if err != nil {
					p.RecordScheduledRun("backup", "fail", err.Error(), time.Since(start))
				} else {
					p.RecordScheduledRun("backup", "ok", bk.Name, time.Since(start))
				}
			}
		}
	}()
	return nil
}

// LocaleDef registers an extra interface language at runtime.
// Core ships en and ru only; host applications may register additional locales via AddLocale.
type LocaleDef struct {
	Code     string            `json:"code"`
	Label    string            `json:"label"`
	Messages map[string]string `json:"messages,omitempty"`
}

var localeCodeRe = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-zA-Z0-9]{2,8})*$`)

// AddLocale registers an additional interface language and optional message overrides.
func (p *Panel) AddLocale(loc LocaleDef) error {
	loc.Code = strings.ToLower(strings.TrimSpace(loc.Code))
	if !localeCodeRe.MatchString(loc.Code) {
		return fmt.Errorf("invalid locale code %q", loc.Code)
	}
	if strings.TrimSpace(loc.Label) == "" {
		loc.Label = strings.ToUpper(loc.Code)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, existing := range p.locales {
		if existing.Code == loc.Code {
			p.locales[i] = loc
			return nil
		}
	}
	p.locales = append(p.locales, loc)
	return nil
}

func (p *Panel) isAllowedLocale(code string) bool {
	if code == "en" || code == "ru" {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.locales {
		if l.Code == code {
			return true
		}
	}
	return false
}

func (p *Panel) localeList() ([]map[string]string, map[string]map[string]string) {
	list := []map[string]string{
		{"code": "en", "label": "English"},
		{"code": "ru", "label": "Русский"},
	}
	msgs := map[string]map[string]string{}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.locales {
		if l.Code != "en" && l.Code != "ru" {
			list = append(list, map[string]string{"code": l.Code, "label": l.Label})
		}
		if len(l.Messages) > 0 {
			msgs[l.Code] = l.Messages
		}
	}
	return list, msgs
}

// ThemeDef defines a custom theme contributed by a plugin.
type ThemeDef struct {
	Name   string            `json:"name"`
	Label  string            `json:"label"`
	Tokens map[string]string `json:"tokens,omitempty"`
}

// Banner defines a global UI banner contributed by a plugin.
type Banner struct {
	ID      string `json:"id"`
	Tone    string `json:"tone,omitempty"` // "info", "warn", "danger"
	Message string `json:"message"`
	Href    string `json:"href,omitempty"`
}

// Plugin is a unified extension unit registered via Panel.Use.
// It can contribute migrations, HTTP routes, actions, tabs, dashboards, pages, themes, banners, locales, and settings.
type PanelPlugin struct {
	Name       string
	Label      string
	Icon       string
	SuperOnly  bool
	Handler    http.Handler
	Migrations []func(ctx context.Context) error
	Actions    []CustomAction
	Tabs       map[string][]Tab // "dataset/collection" -> tabs
	Dashboards []Dashboard
	Pages      []CustomPage
	Themes     []ThemeDef
	Banners    []Banner
	Locales    []LocaleDef
	Settings   []SettingDef
}

// Use registers a unified Plugin, running its migrations and wiring all contributed capabilities.
func (p *Panel) Use(ctx context.Context, pl PanelPlugin) error {
	if strings.TrimSpace(pl.Name) == "" {
		return errors.New("plugin name is required")
	}
	for _, mig := range pl.Migrations {
		if mig == nil {
			continue
		}
		if err := mig(ctx); err != nil {
			return fmt.Errorf("plugin %s migration: %w", pl.Name, err)
		}
	}
	if pl.Handler != nil {
		p.RegisterPlugin(ExternalPlugin{
			Name:      pl.Name,
			Label:     pl.Label,
			Icon:      pl.Icon,
			SuperOnly: pl.SuperOnly,
			Handler:   pl.Handler,
		})
	}
	for _, act := range pl.Actions {
		p.AddAction(act)
	}
	for key, tabs := range pl.Tabs {
		parts := strings.SplitN(key, "/", 2)
		if len(parts) == 2 {
			p.AddTabs(parts[0], parts[1], tabs...)
		}
	}
	for _, d := range pl.Dashboards {
		p.AddDashboard(d)
	}
	for _, pg := range pl.Pages {
		p.AddPage(pg)
	}
	for _, loc := range pl.Locales {
		if err := p.AddLocale(loc); err != nil {
			return err
		}
	}
	for _, st := range pl.Settings {
		p.AddSetting(st)
	}
	p.mu.Lock()
	p.themes = append(p.themes, pl.Themes...)
	p.banners = append(p.banners, pl.Banners...)
	p.usedPlugins = append(p.usedPlugins, pl.Name)
	p.mu.Unlock()
	return nil
}

func (p *Panel) accountProvider() auth.AccountProvider {
	if p.cfg.Account != nil {
		return p.cfg.Account
	}
	if p.cfg.Users != nil {
		return auth.NewUsersAccountProvider(p.cfg.Users)
	}
	if p.cfg.Redirect != nil {
		if ap, ok := p.cfg.Redirect.(auth.AccountProvider); ok {
			return ap
		}
	}
	return nil
}

func (p *Panel) handleProfilePassword(w http.ResponseWriter, r *http.Request, s meta.Session) {
	ap := p.accountProvider()
	if ap == nil {
		writeErr(w, http.StatusNotImplemented, "auth_provider_unsupported", "Password changes are managed by your identity provider.")
		return
	}
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	errs := map[string]string{}
	if strings.TrimSpace(body.CurrentPassword) == "" {
		errs["currentPassword"] = "required"
	}
	if len(body.NewPassword) < 8 {
		errs["newPassword"] = "min 8 characters"
	}
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if p.cfg.Account == nil && p.cfg.Users != nil {
		wr := fgauth.WebRequest(r.Context())
		if wr == nil || !lgauth.CheckPassword(wr, body.CurrentPassword) {
			writeErr(w, http.StatusForbidden, "invalid_password", "Current password is incorrect.")
			return
		}
		if err := lgauth.UpdatePassword(wr, body.NewPassword); err != nil {
			coreErr(w, err)
			return
		}
	} else if err := ap.ChangePassword(r.Context(), s.Username, body.CurrentPassword, body.NewPassword); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeErr(w, http.StatusForbidden, "invalid_password", "Current password is incorrect.")
			return
		}
		coreErr(w, err)
		return
	}
	csrf := ""
	if sess := fgauth.Session(r.Context()); sess != nil {
		csrf = sess.Token()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf": csrf})
}

func (p *Panel) handleProfileEmail(w http.ResponseWriter, r *http.Request, s meta.Session) {
	ap := p.accountProvider()
	if ap == nil {
		writeErr(w, http.StatusNotImplemented, "auth_provider_unsupported", "Email changes are managed by your identity provider.")
		return
	}
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		Email           string `json:"email"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	errs := map[string]string{}
	if strings.TrimSpace(body.CurrentPassword) == "" {
		errs["currentPassword"] = "required"
	}
	email := strings.TrimSpace(body.Email)
	if email == "" || !strings.Contains(email, "@") {
		errs["email"] = "invalid"
	}
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if err := ap.ChangeEmail(r.Context(), s.Username, body.CurrentPassword, email); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeErr(w, http.StatusForbidden, "invalid_password", "Current password is incorrect.")
			return
		}
		coreErr(w, err)
		return
	}
	if prof, err := p.meta.GetProfile(r.Context(), s.Username); err == nil {
		prof.Email = email
		_ = p.meta.PutProfile(r.Context(), prof)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": email})
}
