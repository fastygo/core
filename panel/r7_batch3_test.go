package panel_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/auth"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

type mockAccountProvider struct {
	password string
	email    string
}

func (m *mockAccountProvider) ChangePassword(_ context.Context, _, cur, next string) error {
	if cur != m.password {
		return auth.ErrInvalidCredentials
	}
	m.password = next
	return nil
}

func (m *mockAccountProvider) ChangeEmail(_ context.Context, _, cur, next string) error {
	if cur != m.password {
		return auth.ErrInvalidCredentials
	}
	m.email = next
	return nil
}

func TestR7Batch3_QueueHealthBackupsPluginLocalesProfile(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	// 1. Queue monitor: running, delayed, scheduler history, batch retry, delete
	done := p.TrackRunningJob("job-run-1", "sales", "sync")
	p.ScheduleDelayedJob("job-del-1", "sales", "digest", time.Now().Add(time.Hour))
	p.RecordScheduledRun("nightly", "ok", "all good", 12*time.Millisecond)

	rw, q := c.do("GET", "/admin/api/plugins/queue", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("queue get: %d %s", rw.Code, rw.Body.String())
	}
	if len(q["running"].([]any)) != 1 || len(q["delayed"].([]any)) != 1 || len(q["scheduler"].([]any)) != 1 {
		t.Fatalf("unexpected queue snapshot: %+v", q)
	}
	done()

	rw, _ = c.do("POST", "/admin/api/plugins/queue/retry-all", map[string]any{})
	if rw.Code != http.StatusOK {
		t.Fatalf("queue retry-all: %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("DELETE", "/admin/api/plugins/queue/sales/job-del-1", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("queue delete: %d %s", rw.Code, rw.Body.String())
	}

	// 2. System health includes Cache, Queue, Scheduler
	rw, health := c.do("GET", "/admin/api/plugins/health", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("health: %d %s", rw.Code, rw.Body.String())
	}
	seen := map[string]bool{}
	for _, raw := range health["checks"].([]any) {
		seen[raw.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"Database", "Panel store", "Cache", "Queue", "Scheduler"} {
		if !seen[want] {
			t.Fatalf("health missing %q check: %+v", want, health["checks"])
		}
	}

	// 3. Backup scheduler validation
	schedCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := p.StartBackupScheduler(schedCtx, "03:30"); err != nil {
		t.Fatalf("StartBackupScheduler: %v", err)
	}
	if err := p.StartBackupScheduler(schedCtx, "99:99"); err == nil {
		t.Fatal("expected error for invalid schedule")
	}

	// 4. Unified Plugin mechanism + extra locale registration (never Arabic)
	migRan := false
	err := p.Use(context.Background(), panel.PanelPlugin{
		Name:  "demo_ext",
		Label: "Demo Ext",
		Migrations: []func(context.Context) error{
			func(context.Context) error { migRan = true; return nil },
		},
		Themes:  []panel.ThemeDef{{Name: "ocean", Label: "Ocean"}},
		Banners: []panel.Banner{{ID: "b1", Tone: "info", Message: "Maintenance at 02:00"}},
		Locales: []panel.LocaleDef{{Code: "de", Label: "Deutsch", Messages: map[string]string{"dashboard": "Übersicht"}}},
	})
	if err != nil || !migRan {
		t.Fatalf("Panel.Use: err=%v migRan=%v", err, migRan)
	}
	rw, metaOut := c.do("GET", "/admin/api/meta", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("meta: %d", rw.Code)
	}
	if len(metaOut["locales"].([]any)) != 3 || len(metaOut["themes"].([]any)) != 1 || len(metaOut["banners"].([]any)) != 1 {
		t.Fatalf("unexpected meta after Use: locales=%v themes=%v banners=%v", metaOut["locales"], metaOut["themes"], metaOut["banners"])
	}

	// Profile accepts registered extra locale "de"
	rw, _ = c.do("PATCH", "/admin/api/profile", map[string]any{"displayName": "Admin", "locale": "de", "timezone": "UTC"})
	if rw.Code != http.StatusOK {
		t.Fatalf("profile patch de: %d %s", rw.Code, rw.Body.String())
	}

	// 5. Profile password/email without AccountProvider returns 501
	rw, _ = c.do("POST", "/admin/api/profile/password", map[string]any{"currentPassword": "a", "newPassword": "newpassword123"})
	if rw.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 without AccountProvider, got %d", rw.Code)
	}

	// 6. Profile password/email WITH AccountProvider + remote backup mirror
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	m := openMeta(t, ":memory:")
	remote := storage.NewMemory()
	ap := &mockAccountProvider{password: "secret123", email: "old@example.com"}
	p2 := panel.New(svc, m, panel.Config{Dev: true, Media: st, Backups: storage.NewMemory(), RemoteBackups: remote, Account: ap})
	_ = p2.SeedRoles(ctx)
	c2 := &client{t: t, h: p2.Handler()}
	c2.login("admin", "admin@123")

	rw, _ = c2.do("POST", "/admin/api/profile/password", map[string]any{"currentPassword": "wrong", "newPassword": "newpassword123"})
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong current password, got %d", rw.Code)
	}
	rw, _ = c2.do("POST", "/admin/api/profile/password", map[string]any{"currentPassword": "secret123", "newPassword": "newpassword123"})
	if rw.Code != http.StatusOK || ap.password != "newpassword123" {
		t.Fatalf("password change failed: code=%d pw=%q", rw.Code, ap.password)
	}
	rw, _ = c2.do("POST", "/admin/api/profile/email", map[string]any{"currentPassword": "newpassword123", "email": "new@example.com"})
	if rw.Code != http.StatusOK || ap.email != "new@example.com" {
		t.Fatalf("email change failed: code=%d email=%q", rw.Code, ap.email)
	}
	rw, bk := c2.do("POST", "/admin/api/plugins/backups", nil)
	if rw.Code != http.StatusCreated {
		t.Fatalf("create backup: %d %s", rw.Code, rw.Body.String())
	}
	if _, err := remote.Get(ctx, "backups/"+bk["name"].(string)); err != nil {
		t.Fatalf("backup not mirrored to remote storage: %v", err)
	}
}
