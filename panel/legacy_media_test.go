package panel_test

import (
	"context"
	"database/sql"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLegacyMediaOrderAndRepair(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "panel.db")
	m, err := meta.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	times := []struct {
		name string
		at   int64
	}{{"a", 1600000000}, {"b", 1700000000}, {"c", 1600000000}}
	for _, x := range times {
		b := []byte(x.name)
		d := digestOf(b)
		files[d] = b
		if err := m.PutUploadMeta(ctx, meta.UploadMeta{Digest: d, Name: x.name, MIME: "text/plain", UploadedBy: "admin"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE uploads SET created_at = ? WHERE digest = ?", x.at, d); err != nil {
			t.Fatal(err)
		}
	}
	legacy, err := m.ListUploads(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	var want []any
	for _, u := range legacy {
		want = append(want, u.Name)
	}
	read := func(_ context.Context, d string) ([]byte, error) { return files[d], nil }
	if _, err := p.MigrateFileUploads(ctx, read); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")
	check := func() {
		t.Helper()
		_, out := c.do("GET", "/admin/api/uploads", nil)
		var got []any
		for _, row := range out["uploads"].([]any) {
			got = append(got, row.(map[string]any)["name"])
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("order = %v, want %v", got, want)
		}
		recs, err := svc.ListRecords(ctx, domain.OfflinePrincipal{}, "panel-media", "media")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			created, updated := "2020-09-13T12:26:40Z", "2020-09-13T12:26:40Z"
			if r.Data["filename"] == "b" {
				created, updated = "2023-11-14T22:13:20Z", "2023-11-14T22:13:20Z"
			}
			if r.Data["filename"] == "a" && r.Data["updatedAt"] != updated {
				updated = "2020-09-13T12:28:20Z"
			}
			if r.Data["createdAt"] != created || r.Data["uploadedAt"] != created || r.Data["updatedAt"] != updated {
				t.Fatalf("timestamps = %v", r.Data)
			}
		}
	}
	check()

	// Simulate a record migrated by the previous version, with an additional legacy updated_at column.
	admin := domain.OfflinePrincipal{}
	if _, err := db.Exec("ALTER TABLE uploads ADD COLUMN updated_at INTEGER"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE uploads SET updated_at = created_at + 100 WHERE name = 'a'"); err != nil {
		t.Fatal(err)
	}
	recs, _ := svc.ListRecords(ctx, admin, "panel-media", "media")
	for _, r := range recs {
		if _, err := svc.PatchRecord(ctx, admin, "panel-media", "media", r.ID, map[string]any{
			"createdAt": nil, "updatedAt": nil, "legacyOrder": nil, "uploadedAt": "2026-01-01T00:00:00Z",
		}, r.Version); err != nil {
			t.Fatal(err)
		}
	}
	// Restore the legacy table to the newer schema only for the repair run.
	res, err := p.MigrateFileUploads(ctx, read)
	if err != nil || res.Repaired != 3 {
		t.Fatalf("repair = %+v, %v", res, err)
	}
	check()
	before, _ := svc.ListRecords(ctx, admin, "panel-media", "media")
	res, err = p.MigrateFileUploads(ctx, read)
	if err != nil || res.Repaired != 0 {
		t.Fatalf("repeated repair = %+v, %v", res, err)
	}
	after, _ := svc.ListRecords(ctx, admin, "panel-media", "media")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repeated repair changed media records")
	}
}
