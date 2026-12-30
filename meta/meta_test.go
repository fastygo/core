package meta_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fastygo/core/meta"
)

func TestLegacyMigrationToDefaultTenant(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Pre-tenancy schema (no tenant_id columns, uploads PK on digest only).
	legacy := `
CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, username TEXT NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL, provider TEXT NOT NULL, impersonator TEXT NOT NULL DEFAULT '', csrf TEXT NOT NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL);
CREATE TABLE trash (dataset TEXT NOT NULL, collection TEXT NOT NULL, id TEXT NOT NULL, data TEXT NOT NULL, version INTEGER NOT NULL, created_at TEXT NOT NULL, deleted_at INTEGER NOT NULL, deleted_by TEXT NOT NULL, PRIMARY KEY (dataset, collection, id));
CREATE TABLE activity (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, actor TEXT NOT NULL, dataset TEXT NOT NULL, collection TEXT NOT NULL, record_id TEXT NOT NULL, action TEXT NOT NULL);
CREATE TABLE logs (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, level TEXT NOT NULL, message TEXT NOT NULL, attrs TEXT NOT NULL DEFAULT '{}');
CREATE TABLE backups (name TEXT PRIMARY KEY, created_at INTEGER NOT NULL, size INTEGER NOT NULL, kind TEXT NOT NULL);
CREATE TABLE views (id TEXT PRIMARY KEY, user_id TEXT NOT NULL, resource TEXT NOT NULL, name TEXT NOT NULL, query TEXT NOT NULL, shared INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE uploads (digest TEXT PRIMARY KEY, name TEXT NOT NULL, mime TEXT NOT NULL, image INTEGER NOT NULL DEFAULT 0, size INTEGER NOT NULL, uploaded_by TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE notifications (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id TEXT NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', read_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
`
	if _, err := raw.ExecContext(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	exp := time.Now().Add(time.Hour).Unix()
	stmts := []string{
		fmt.Sprintf("INSERT INTO sessions VALUES ('h1','u1','admin','Admin','admin','dev','','csrf1',%d,%d)", now, exp),
		`INSERT INTO trash VALUES ('sales','deals','d1','{"title":"Legacy"}',1,'2026-01-01T00:00:00Z',100,'admin')`,
		"INSERT INTO activity (at,actor,dataset,collection,record_id,action) VALUES (100,'admin','sales','deals','d1','created')",
		"INSERT INTO logs (at,level,message,attrs) VALUES (100,'warn','legacy warning','{}')",
		"INSERT INTO backups VALUES ('backup-legacy.json',100,42,'manual')",
		"INSERT INTO views VALUES ('v1','admin','sales/deals','Legacy view','q=a',1,100)",
		"INSERT INTO uploads VALUES ('0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef','legacy.png','image/png',1,16,'admin',100)",
		"INSERT INTO notifications (user_id,title,body,url,read_at,created_at) VALUES ('admin','Legacy notice','','',0,100)",
	}
	for _, q := range stmts {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed legacy %s: %v", q, err)
		}
	}
	raw.Close()

	st, err := meta.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open migrated db: %v", err)
	}
	defer st.Close()

	// Legacy rows are accessible in the default tenant and invisible in another tenant.
	if s, err := st.Session(ctx, "h1"); err != nil || s.Username != "admin" {
		t.Fatalf("session: %v %v", s, err)
	}
	if tr, err := st.Trash(ctx, meta.DefaultTenant, "sales", "deals"); err != nil || len(tr) != 1 {
		t.Fatalf("default trash: %v %v", tr, err)
	}
	if tr, err := st.Trash(ctx, "other", "sales", "deals"); err != nil || len(tr) != 0 {
		t.Fatalf("other trash: %v %v", tr, err)
	}
	if act, err := st.RecentActivity(ctx, meta.DefaultTenant, 10); err != nil || len(act) != 1 {
		t.Fatalf("default activity: %v %v", act, err)
	}
	if act, err := st.RecentActivity(ctx, "other", 10); err != nil || len(act) != 0 {
		t.Fatalf("other activity: %v %v", act, err)
	}
	if logs, err := st.Logs(ctx, meta.DefaultTenant, "", "", 10); err != nil || len(logs) != 1 {
		t.Fatalf("default logs: %v %v", logs, err)
	}
	if logs, err := st.Logs(ctx, "other", "", "", 10); err != nil || len(logs) != 0 {
		t.Fatalf("other logs: %v %v", logs, err)
	}
	if bks, err := st.Backups(ctx, meta.DefaultTenant); err != nil || len(bks) != 1 {
		t.Fatalf("default backups: %v %v", bks, err)
	}
	if bks, err := st.Backups(ctx, "other"); err != nil || len(bks) != 0 {
		t.Fatalf("other backups: %v %v", bks, err)
	}
	if views, err := st.ListViews(ctx, meta.DefaultTenant, "admin", "sales/deals"); err != nil || len(views) != 1 {
		t.Fatalf("default views: %v %v", views, err)
	}
	if views, err := st.ListViews(ctx, "other", "admin", "sales/deals"); err != nil || len(views) != 0 {
		t.Fatalf("other views: %v %v", views, err)
	}
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if ups, err := st.ListUploads(ctx, meta.DefaultTenant); err != nil || len(ups) != 1 {
		t.Fatalf("default uploads: %v %v", ups, err)
	}
	if ok, _ := st.HasUpload(ctx, "other", digest); ok {
		t.Fatal("other tenant should not own migrated upload")
	}
	// Same digest can be uploaded independently by another tenant without overwriting default.
	if err := st.PutUploadMeta(ctx, meta.UploadMeta{TenantID: "other", Digest: digest, Name: "other.png", MIME: "image/png", Image: true, Size: 16, UploadedBy: "admin"}); err != nil {
		t.Fatalf("same digest in other tenant: %v", err)
	}
	if n, err := st.UploadRefCount(ctx, digest); err != nil || n != 2 {
		t.Fatalf("refcount = %d, %v", n, err)
	}
	if err := st.DeleteUploadMeta(ctx, "other", digest); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.HasUpload(ctx, meta.DefaultTenant, digest); !ok {
		t.Fatal("default upload should survive other tenant delete")
	}
	if notifs, unread, err := st.ListNotifications(ctx, meta.DefaultTenant, "admin", 10); err != nil || len(notifs) != 1 || unread != 1 {
		t.Fatalf("default notifs: %v %d %v", notifs, unread, err)
	}
	if notifs, unread, err := st.ListNotifications(ctx, "other", "admin", 10); err != nil || len(notifs) != 0 || unread != 0 {
		t.Fatalf("other notifs: %v %d %v", notifs, unread, err)
	}
	if err := st.MarkNotificationRead(ctx, "other", 1, "admin"); !errors.Is(err, meta.ErrNotFound) {
		t.Fatalf("cross-tenant mark read = %v, want ErrNotFound", err)
	}
}
