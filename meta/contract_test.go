package meta_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fastygo/core/meta"
)

var schemaSeq atomic.Int64

// PostgresDSN creates an isolated PostgreSQL schema for one test and returns a DSN using it.
// Tests skip PostgreSQL when CORE_TEST_POSTGRES_DSN is not set.
func PostgresDSN(t *testing.T) string {
	t.Helper()
	base := os.Getenv("CORE_TEST_POSTGRES_DSN")
	if base == "" {
		t.Skip("CORE_TEST_POSTGRES_DSN is not set")
	}
	schema := fmt.Sprintf("t_%d_%d", time.Now().UnixNano(), schemaSeq.Add(1))
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE")
		db.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// Each opens a fresh panel store for every supported database.
func Each(t *testing.T, fn func(t *testing.T, s *meta.Store)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		s, err := meta.Open(context.Background(), filepath.Join(t.TempDir(), "panel.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		fn(t, s)
	})
	t.Run("postgres", func(t *testing.T) {
		s, err := meta.OpenDSN(context.Background(), PostgresDSN(t))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if s.Dialect() != "postgres" {
			t.Fatalf("dialect = %q", s.Dialect())
		}
		fn(t, s)
	})
}

func TestPanelStoreContract(t *testing.T) {
	Each(t, func(t *testing.T, s *meta.Store) {
		ctx := context.Background()
		now := time.Now()

		// Sessions, including replacement and tenant.
		sess := meta.Session{TokenHash: "h1", UserID: "u1", Username: "admin", Name: "Admin", Role: "admin", Provider: "dev", TenantID: "acme", CSRF: "c1", ExpiresAt: now.Add(time.Hour)}
		if err := s.PutSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		sess.Role = "editor"
		if err := s.PutSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		got, err := s.Session(ctx, "h1")
		if err != nil || got.Role != "editor" || got.TenantID != "acme" {
			t.Fatalf("session: %+v %v", got, err)
		}
		if err := s.PutSession(ctx, meta.Session{TokenHash: "old", Username: "admin", ExpiresAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Session(ctx, "old"); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("expired session: %v", err)
		}

		// Trash is isolated by tenant; staging returns the replaced entry.
		item := meta.TrashItem{TenantID: "acme", Dataset: "sales", Collection: "deals", ID: "d1", Data: map[string]any{"title": "One"}, Version: 1, CreatedAt: "2026-01-01T00:00:00Z", DeletedAt: now, DeletedBy: "admin"}
		if prev, err := s.StageTrash(ctx, item); err != nil || prev != nil {
			t.Fatalf("stage: %+v %v", prev, err)
		}
		item.TenantID = "beta"
		item.Data = map[string]any{"title": "Two"}
		prev, err := s.StageTrash(ctx, item)
		if err != nil || prev == nil || prev.TenantID != "acme" || prev.Data["title"] != "One" {
			t.Fatalf("stage replace: %+v %v", prev, err)
		}
		if list, err := s.Trash(ctx, "acme", "sales", "deals"); err != nil || len(list) != 0 {
			t.Fatalf("acme trash: %v %v", list, err)
		}
		if list, err := s.Trash(ctx, "beta", "sales", "deals"); err != nil || len(list) != 1 || list[0].Data["title"] != "Two" {
			t.Fatalf("beta trash: %v %v", list, err)
		}
		if counts, err := s.TrashCounts(ctx, "beta"); err != nil || counts["sales/deals"] != 1 {
			t.Fatalf("counts: %v %v", counts, err)
		}
		if _, err := s.TrashItem(ctx, "acme", "sales", "deals", "d1"); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("cross-tenant trash item: %v", err)
		}
		if err := s.DropTrash(ctx, "beta", "sales", "deals", "d1"); err != nil {
			t.Fatal(err)
		}
		if err := s.DropTrash(ctx, "beta", "sales", "deals", "d1"); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("second drop: %v", err)
		}

		// Roles and users.
		if err := s.PutRole(ctx, meta.Role{Name: "editor", Label: "Editor", Grants: map[string][]string{"*": {"read"}}}); err != nil {
			t.Fatal(err)
		}
		if err := s.PutRole(ctx, meta.Role{Name: "editor", Label: "Editors"}); err != nil {
			t.Fatal(err)
		}
		roles, err := s.Roles(ctx)
		if err != nil || len(roles) != 1 || roles[0].Label != "Editors" {
			t.Fatalf("roles: %+v %v", roles, err)
		}
		if err := s.PutUser(ctx, "ann", "Ann", "editor"); err != nil {
			t.Fatal(err)
		}
		if err := s.UpdateUserName(ctx, "ann", "Anna"); err != nil {
			t.Fatal(err)
		}
		if role, err := s.UserRole(ctx, "ann"); err != nil || role != "editor" {
			t.Fatalf("user role: %q %v", role, err)
		}
		if users, err := s.Users(ctx); err != nil || len(users) != 1 || users[0]["name"] != "Anna" || users[0]["role"] != "editor" {
			t.Fatalf("users: %v %v", users, err)
		}

		// Activity and logs.
		for _, tid := range []string{"acme", "beta"} {
			if err := s.LogActivity(ctx, meta.Activity{TenantID: tid, At: now, Actor: "admin", Dataset: "sales", Collection: "deals", RecordID: "d1", Action: "created"}); err != nil {
				t.Fatal(err)
			}
		}
		if a, err := s.RecentActivity(ctx, "acme", 10); err != nil || len(a) != 1 {
			t.Fatalf("activity: %v %v", a, err)
		}
		if err := s.WriteLog(ctx, "acme", "warn", "Disk Almost Full", nil); err != nil {
			t.Fatal(err)
		}
		if err := s.WriteLog(ctx, "beta", "error", "other", nil); err != nil {
			t.Fatal(err)
		}
		if logs, err := s.Logs(ctx, "acme", "", "almost", 10); err != nil || len(logs) != 1 {
			t.Fatalf("case-insensitive log search: %v %v", logs, err)
		}
		if logs, err := s.Logs(ctx, "acme", "error", "", 10); err != nil || len(logs) != 0 {
			t.Fatalf("level filter: %v %v", logs, err)
		}

		// Backups.
		if err := s.PutBackup(ctx, meta.Backup{TenantID: "acme", Name: "b.json", CreatedAt: now, Size: 3, Kind: "manual"}); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.HasBackup(ctx, "beta", "b.json"); err != nil || ok {
			t.Fatalf("cross-tenant backup: %v %v", ok, err)
		}
		if b, err := s.Backups(ctx, "acme"); err != nil || len(b) != 1 {
			t.Fatalf("backups: %v %v", b, err)
		}

		// Saved views.
		if err := s.PutView(ctx, meta.SavedView{ID: "v1", TenantID: "acme", UserID: "ann", Resource: "sales/deals", Name: "Mine", Query: "q=1"}); err != nil {
			t.Fatal(err)
		}
		if v, err := s.ListViews(ctx, "acme", "bob", "sales/deals"); err != nil || len(v) != 0 {
			t.Fatalf("private view visible: %v %v", v, err)
		}
		if err := s.DeleteView(ctx, "acme", "v1", "bob"); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("foreign delete: %v", err)
		}

		// Uploads.
		digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		for _, tid := range []string{"acme", "beta"} {
			if err := s.PutUploadMeta(ctx, meta.UploadMeta{TenantID: tid, Digest: digest, Name: "a.png", MIME: "image/png", Image: true, Size: 9, UploadedBy: "ann"}); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := s.UploadRefCount(ctx, digest); err != nil || n != 2 {
			t.Fatalf("refcount %d %v", n, err)
		}
		if ups, err := s.ListUploads(ctx, "acme"); err != nil || len(ups) != 1 || !ups[0].Image {
			t.Fatalf("uploads: %+v %v", ups, err)
		}

		// Notifications.
		if err := s.AddNotification(ctx, "acme", "ann", "Hello", "", ""); err != nil {
			t.Fatal(err)
		}
		list, unread, err := s.ListNotifications(ctx, "acme", "ann", 10)
		if err != nil || len(list) != 1 || unread != 1 {
			t.Fatalf("notifications: %v %d %v", list, unread, err)
		}
		if err := s.MarkNotificationRead(ctx, "beta", list[0].ID, "ann"); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("cross-tenant read: %v", err)
		}
		if err := s.MarkAllNotificationsRead(ctx, "acme", "ann"); err != nil {
			t.Fatal(err)
		}
		if _, unread, _ := s.ListNotifications(ctx, "acme", "ann", 10); unread != 0 {
			t.Fatalf("unread after mark all = %d", unread)
		}

		// Profiles.
		if err := s.PutProfile(ctx, meta.Profile{Username: "ann", DisplayName: "Anna", Locale: "ru", Timezone: "UTC"}); err != nil {
			t.Fatal(err)
		}
		if err := s.PutProfile(ctx, meta.Profile{Username: "ann", DisplayName: "Ann A.", Locale: "en", Timezone: "UTC"}); err != nil {
			t.Fatal(err)
		}
		if p, err := s.GetProfile(ctx, "ann"); err != nil || p.DisplayName != "Ann A." {
			t.Fatalf("profile: %+v %v", p, err)
		}
		if err := s.Ping(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

func TestOpenDSNRejectsUnsupportedEngines(t *testing.T) {
	for _, dsn := range []string{"", "memory://", "mysql://localhost/x"} {
		if _, err := meta.OpenDSN(context.Background(), dsn); err == nil {
			t.Errorf("%q should be rejected", dsn)
		}
	}
}

func TestImportPanelDBIntoPostgres(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "panel.db")
	src, err := meta.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.PutUser(ctx, "ann", "Ann", "editor"); err != nil {
		t.Fatal(err)
	}
	if err := src.PutTrash(ctx, meta.TrashItem{TenantID: "beta", Dataset: "sales", Collection: "deals", ID: "d1", Data: map[string]any{"title": "Kept"}, Version: 2, DeletedAt: time.Now(), DeletedBy: "ann"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := src.LogActivity(ctx, meta.Activity{TenantID: "beta", At: time.Now(), Actor: "ann", Dataset: "sales", Collection: "deals", RecordID: "d1", Action: "deleted"}); err != nil {
			t.Fatal(err)
		}
	}
	src.Close()

	dsn := PostgresDSN(t)
	dst, err := meta.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := dst.ImportSQLite(ctx, path)
	if err != nil || !copied {
		t.Fatalf("import: copied=%v err=%v", copied, err)
	}
	if role, err := dst.UserRole(ctx, "ann"); err != nil || role != "editor" {
		t.Fatalf("imported user: %q %v", role, err)
	}
	if items, err := dst.Trash(ctx, "beta", "sales", "deals"); err != nil || len(items) != 1 || items[0].Data["title"] != "Kept" {
		t.Fatalf("imported trash: %v %v", items, err)
	}
	if a, err := dst.RecentActivity(ctx, "beta", 10); err != nil || len(a) != 3 {
		t.Fatalf("imported activity: %v %v", a, err)
	}
	// New identity values continue after the imported rows.
	if err := dst.LogActivity(ctx, meta.Activity{TenantID: "beta", At: time.Now(), Actor: "ann", Action: "restored"}); err != nil {
		t.Fatalf("activity after import: %v", err)
	}
	dst.Close()

	// A second start does not import again or duplicate rows.
	dst, err = meta.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if copied, err := dst.ImportSQLite(ctx, path); err != nil || copied {
		t.Fatalf("second import: copied=%v err=%v", copied, err)
	}
	if a, err := dst.RecentActivity(ctx, "beta", 10); err != nil || len(a) != 4 {
		t.Fatalf("activity after restart: %v %v", a, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("panel.db should be kept: %v", err)
	}
}
