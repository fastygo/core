package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

func TestCreateTenantBackupsIsolatesTenantsAndRestoresIndependently(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}

	for _, ds := range []string{"sales_org_a", "sales_org_b"} {
		if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_a", "contacts", "ca1", map[string]any{
		"name": "Alice OrgA", "company": "OrgA", "email": "alice@orga.test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_a", "deals", "da1", map[string]any{
		"title": "OrgA Deal Original", "pipeline": "default", "stage": "new", "status": "open",
		"contactId": "ca1", "amount": float64(1000), "lastActivityAt": "2027-01-01T10:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_b", "contacts", "cb1", map[string]any{
		"name": "Bob OrgB", "company": "OrgB", "email": "bob@orgb.test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_b", "deals", "db1", map[string]any{
		"title": "OrgB Secret Deal", "pipeline": "default", "stage": "won", "status": "won",
		"contactId": "cb1", "amount": float64(9900), "lastActivityAt": "2027-01-01T11:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	orgA := panel.Tenant{ID: "org-a", Name: "Org A", Datasets: []string{"sales_org_a"}}
	orgB := panel.Tenant{ID: "org-b", Name: "Org B", Datasets: []string{"sales_org_b"}}
	allTenants := []panel.Tenant{orgA, orgB}

	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	c, p, _ := newTestPanel(t, svc, m, panel.Config{
		Media:   st,
		Backups: blobs,
		Dev:     true,
		Tenancy: &panel.Tenancy{
			Label: "Organization",
			All:   func(_ context.Context) []panel.Tenant { return allTenants },
			Of:    func(_ context.Context, _ meta.Session) []panel.Tenant { return allTenants },
		},
	})
	c.login("admin", "admin@123")

	// Upload distinct attachments for org-a and org-b.
	rec, _ := c.do("POST", "/admin/api/tenant", map[string]any{"id": "org-a"})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch org-a: %d %s", rec.Code, rec.Body)
	}
	orgAFile := []byte("org-a-confidential-contract-bytes")
	upA, outA := uploadPNG(t, c, "orga.txt", orgAFile)
	if upA.Code != http.StatusCreated && upA.Code != http.StatusOK {
		t.Fatalf("upload org-a: %d %s", upA.Code, upA.Body)
	}
	urlA, _ := outA["url"].(string)
	if urlA == "" {
		t.Fatalf("missing urlA: %+v", outA)
	}

	rec, _ = c.do("POST", "/admin/api/tenant", map[string]any{"id": "org-b"})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch org-b: %d %s", rec.Code, rec.Body)
	}
	orgBFile := []byte("org-b-private-invoice-bytes")
	upB, outB := uploadPNG(t, c, "orgb.txt", orgBFile)
	if upB.Code != http.StatusCreated && upB.Code != http.StatusOK {
		t.Fatalf("upload org-b: %d %s", upB.Code, upB.Body)
	}
	urlB, _ := outB["url"].(string)
	if urlB == "" {
		t.Fatalf("missing urlB: %+v", outB)
	}

	// Run scheduled multi-tenant backup with a plain background context (no tenant attached).
	backups, err := p.CreateTenantBackups(ctx, "scheduled")
	if err != nil {
		t.Fatalf("CreateTenantBackups: %v", err)
	}
	if len(backups) != 2 {
		t.Fatalf("expected 2 tenant backups, got %d", len(backups))
	}

	byTenant := map[string]meta.Backup{}
	for _, bk := range backups {
		byTenant[bk.TenantID] = bk
	}
	bkA, okA := byTenant["org-a"]
	bkB, okB := byTenant["org-b"]
	if !okA || !okB {
		t.Fatalf("expected backups for org-a and org-b, got %+v", byTenant)
	}

	// Inspect raw JSON archives: org-a archive must never contain org-b datasets, records, or files.
	rawA, err := blobs.Get(ctx, "backups/"+bkA.Name)
	if err != nil {
		t.Fatalf("read org-a backup: %v", err)
	}
	var parsedA struct {
		Tenant   string                     `json:"tenant"`
		Datasets map[string]json.RawMessage `json:"datasets"`
		Panel    struct {
			Uploads []struct {
				Name string `json:"name"`
			} `json:"uploads"`
		} `json:"panel"`
	}
	if err := json.Unmarshal(rawA, &parsedA); err != nil {
		t.Fatalf("unmarshal org-a backup: %v", err)
	}
	if parsedA.Tenant != "org-a" {
		t.Fatalf("expected tenant=org-a, got %q", parsedA.Tenant)
	}
	if len(parsedA.Datasets) != 1 || parsedA.Datasets["sales_org_a"] == nil {
		t.Fatalf("org-a backup datasets mismatch: %+v", parsedA.Datasets)
	}
	if strings.Contains(string(rawA), "sales_org_b") || strings.Contains(string(rawA), "OrgB Secret Deal") || strings.Contains(string(rawA), "orgb.txt") {
		t.Fatalf("tenant B data leaked into tenant A backup archive")
	}
	if len(parsedA.Panel.Uploads) != 1 || parsedA.Panel.Uploads[0].Name != "orga.txt" {
		t.Fatalf("expected only orga.txt in org-a backup uploads, got %+v", parsedA.Panel.Uploads)
	}

	rawB, err := blobs.Get(ctx, "backups/"+bkB.Name)
	if err != nil {
		t.Fatalf("read org-b backup: %v", err)
	}
	if strings.Contains(string(rawB), "sales_org_a") || strings.Contains(string(rawB), "OrgA Deal Original") || strings.Contains(string(rawB), "orga.txt") {
		t.Fatalf("tenant A data leaked into tenant B backup archive")
	}

	// Mutate org-a after backup (delete original deal, add a post-backup deal) and also add new data to org-b.
	if _, err := svc.DeleteRecord(ctx, admin, "sales_org_a", "deals", "da1"); err != nil {
		t.Fatalf("delete da1: %v", err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_a", "deals", "da2", map[string]any{
		"title": "OrgA Post-Backup Deal", "pipeline": "default", "stage": "new", "status": "open",
		"contactId": "ca1", "amount": float64(2000), "lastActivityAt": "2027-01-02T10:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales_org_b", "deals", "db2", map[string]any{
		"title": "OrgB Post-Backup Deal", "pipeline": "default", "stage": "new", "status": "open",
		"contactId": "cb1", "amount": float64(5000), "lastActivityAt": "2027-01-02T11:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	// Cross-tenant restore must be refused.
	if err := p.RestoreBackup(p.WithTenant(ctx, orgB), bkA.Name); err == nil {
		t.Fatalf("expected cross-tenant restore of org-a backup into org-b to fail")
	}

	// Restore ONLY org-a.
	if err := p.RestoreBackup(p.WithTenant(ctx, orgA), bkA.Name); err != nil {
		t.Fatalf("restore org-a: %v", err)
	}

	// Verify org-a is back to pre-mutation state (da1 restored, da2 removed).
	gotA1, err := svc.GetRecord(ctx, admin, "sales_org_a", "deals", "da1")
	if err != nil {
		t.Fatalf("expected da1 restored: %v", err)
	}
	if gotA1.Data["title"] != "OrgA Deal Original" {
		t.Fatalf("unexpected da1 title: %v", gotA1.Data["title"])
	}
	if _, err := svc.GetRecord(ctx, admin, "sales_org_a", "deals", "da2"); err == nil {
		t.Fatalf("expected post-backup da2 to be removed after restore")
	}

	// Verify org-b is completely untouched (both db1 and post-backup db2 remain intact).
	if _, err := svc.GetRecord(ctx, admin, "sales_org_b", "deals", "db1"); err != nil {
		t.Fatalf("expected org-b db1 untouched: %v", err)
	}
	if _, err := svc.GetRecord(ctx, admin, "sales_org_b", "deals", "db2"); err != nil {
		t.Fatalf("expected org-b post-backup db2 untouched: %v", err)
	}

	// Verify both tenants' attachment bytes download cleanly in their respective contexts.
	download := func(tenantID, u string) []byte {
		rec, _ := c.do("POST", "/admin/api/tenant", map[string]any{"id": tenantID})
		if rec.Code != http.StatusOK {
			t.Fatalf("switch %s: %d %s", tenantID, rec.Code, rec.Body)
		}
		req := httptest.NewRequest(http.MethodGet, u, nil)
		for _, ck := range c.cookies {
			req.AddCookie(ck)
		}
		dl := httptest.NewRecorder()
		c.h.ServeHTTP(dl, req)
		if dl.Code != http.StatusOK {
			t.Fatalf("download %s %s: status=%d body=%s", tenantID, u, dl.Code, dl.Body)
		}
		return dl.Body.Bytes()
	}
	if !bytes.Equal(download("org-a", urlA), orgAFile) {
		t.Fatalf("org-a attachment bytes mismatch after restore")
	}
	if !bytes.Equal(download("org-b", urlB), orgBFile) {
		t.Fatalf("org-b attachment bytes mismatch after org-a restore")
	}
}

func TestPerTenantBackupRetentionIndependent(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	for _, ds := range []string{"sales_org_a", "sales_org_b"} {
		if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
	orgA := panel.Tenant{ID: "org-a", Name: "Org A", Datasets: []string{"sales_org_a"}}
	orgB := panel.Tenant{ID: "org-b", Name: "Org B", Datasets: []string{"sales_org_b"}}
	allTenants := []panel.Tenant{orgA, orgB}

	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	_, p, _ := newTestPanel(t, svc, m, panel.Config{
		Media:                st,
		Backups:              blobs,
		Dev:                  true,
		BackupRetentionCount: 2,
		Tenancy: &panel.Tenancy{
			Label: "Organization",
			All:   func(_ context.Context) []panel.Tenant { return allTenants },
			Of:    func(_ context.Context, _ meta.Session) []panel.Tenant { return allTenants },
		},
	})

	// Create 3 backups for org-a (with distinct timestamps) and 1 for org-b.
	for i := 0; i < 3; i++ {
		if _, err := p.CreateBackup(p.WithTenant(ctx, orgA), "scheduled"); err != nil {
			t.Fatalf("org-a backup %d: %v", i, err)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := p.CreateBackup(p.WithTenant(ctx, orgB), "scheduled"); err != nil {
		t.Fatalf("org-b backup: %v", err)
	}

	listA, err := m.Backups(ctx, "org-a")
	if err != nil {
		t.Fatal(err)
	}
	listB, err := m.Backups(ctx, "org-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(listA) != 2 {
		t.Fatalf("expected org-a retention count 2, got %d", len(listA))
	}
	if len(listB) != 1 {
		t.Fatalf("expected org-b to retain its 1 backup untouched, got %d", len(listB))
	}
}
