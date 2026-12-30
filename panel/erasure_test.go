package panel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

func TestBackupRestoreReappliesErasureTombstones(t *testing.T) {
	c, p, m := setupMeta(t)
	ctx := context.Background()
	c.login("admin", "admin@123")

	rec, out := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"id":   "c-erase",
		"data": map[string]any{"name": "Erase Me", "email": "erased@example.test", "phone": "+79990001122"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create c-erase: %d %s", rec.Code, rec.Body)
	}
	_ = out
	rec, _ = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"id":   "c-trash",
		"data": map[string]any{"name": "Trash Me", "email": "trashed@example.test"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create c-trash: %d %s", rec.Code, rec.Body)
	}
	// Update c-erase so it has history entries.
	_, cur := c.do("GET", "/admin/api/resources/sales/contacts/records/c-erase", nil)
	ver := cur["record"].(map[string]any)["version"]
	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c-erase", map[string]any{
		"version": ver,
		"data":    map[string]any{"name": "Erase Me Updated", "email": "erased2@example.test"},
	}); rec.Code != http.StatusOK {
		t.Fatalf("patch c-erase: %d %s", rec.Code, rec.Body)
	}

	// Take backup before erasure.
	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	bkName := bk["name"].(string)

	// Soft-delete c-trash (stays in trash, not permanently erased).
	if rec, _ := c.do("DELETE", "/admin/api/resources/sales/contacts/records/c-trash", nil); rec.Code != http.StatusOK {
		t.Fatalf("soft delete c-trash: %d %s", rec.Code, rec.Body)
	}
	// Permanently erase c-erase (soft delete + force delete from trash).
	if rec, _ := c.do("DELETE", "/admin/api/resources/sales/contacts/records/c-erase", nil); rec.Code != http.StatusOK {
		t.Fatalf("soft delete c-erase: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("DELETE", "/admin/api/resources/sales/contacts/records/c-erase?force=1", nil); rec.Code != http.StatusOK {
		t.Fatalf("force delete c-erase: %d %s", rec.Code, rec.Body)
	}

	// Simulate an already-marked scrub + a pre-scrub history row to verify restore scrubs history PII.
	if err := m.MarkHistoryPIIScrubbed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.AddHistory(ctx, "default", "admin", "sales", "contacts", "c-trash", "updated",
		map[string]any{"email": "old-raw-pii@example.test"}, map[string]any{"email": "new-raw-pii@example.test"}); err != nil {
		t.Fatal(err)
	}

	// Restore backup taken before the erasure.
	if rec, _ := c.do("POST", "/admin/api/plugins/backups/"+bkName+"/restore", nil); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	// Erased contact must not come back in records or history.
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c-erase", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("erased contact came back after restore: %d %s", rec.Code, rec.Body)
	}
	hist, err := m.History(ctx, "default", "sales", "contacts", "c-erase", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 0 {
		t.Fatalf("erased contact still has %d history entries after restore", len(hist))
	}

	// Soft-deleted (only trashed) contact must come back on restore.
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c-trash", nil); rec.Code != http.StatusOK {
		t.Fatalf("trashed contact did not come back after restore: %d %s", rec.Code, rec.Body)
	}

	// History PII scrub must have run during restore.
	allHist, err := m.AllHistoryRows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range allHist {
		if strings.Contains(row.Before+row.After, "raw-pii@example.test") || strings.Contains(row.Before+row.After, "erased") {
			t.Fatalf("history contains unscrubbed PII or erased record data: %+v", row)
		}
	}
	_ = p
}

func TestBackupRetentionDeletesExpiredBackups(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, Backups: blobs, BackupRetentionDays: 7})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")

	oldName := "backup-20261201-000000-old1.json"
	if err := blobs.Put(ctx, "backups/"+oldName, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := m.PutBackup(ctx, meta.Backup{
		TenantID:  "default",
		Name:      oldName,
		CreatedAt: time.Now().UTC().AddDate(0, 0, -10),
		Size:      2,
		Kind:      "manual",
	}); err != nil {
		t.Fatal(err)
	}

	rec, created := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create backup: %d %s", rec.Code, rec.Body)
	}
	freshName := created["name"].(string)

	hasOld, err := m.HasBackup(ctx, "default", oldName)
	if err != nil || hasOld {
		t.Fatalf("expired backup still in meta: has=%v err=%v", hasOld, err)
	}
	if _, err := blobs.Get(ctx, "backups/"+oldName); err == nil {
		t.Fatal("expired backup blob was not deleted")
	}
	hasFresh, err := m.HasBackup(ctx, "default", freshName)
	if err != nil || !hasFresh {
		t.Fatalf("fresh backup missing: has=%v err=%v", hasFresh, err)
	}
}
