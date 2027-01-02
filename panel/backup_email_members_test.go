package panel_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/appkit"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

// Owner matrix: two organizations, four users. Membership for ops is listed by email only.
const ownerTenantsJSON = `{
  "label": "Organization",
  "tenants": [
    { "id": "org-a", "name": "Org A", "datasets": ["sales_org_a"] },
    { "id": "org-b", "name": "Org B", "datasets": ["sales_org_b"] }
  ],
  "memberships": {
    "alice": ["org-a"],
    "bob": ["org-b"],
    "shared": ["org-a", "org-b"],
    "ops@example.com": ["org-a", "org-b"]
  }
}`

var ownerUsers = []struct{ user, name, role, email string }{
	{"alice", "Alice", "editor", "alice@example.com"},
	{"bob", "Bob", "viewer", "bob@example.com"},
	{"shared", "Shared", "editor", "shared@example.com"},
	{"ops", "Ops", "admin", "ops@example.com"},
}

func ownerTenancy(t *testing.T) *panel.Tenancy {
	t.Helper()
	cfg, err := appkit.ParseTenantsConfig([]byte(ownerTenantsJSON), "tenants.json")
	if err != nil {
		t.Fatal(err)
	}
	ten, err := cfg.Tenancy(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return ten
}

func ownerDatasets(t *testing.T, svc *service.CoreService) {
	t.Helper()
	for _, ds := range []string{"sales_org_a", "sales_org_b"} {
		if _, err := svc.CreateDataset(context.Background(), domain.OfflinePrincipal{}, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
}

func archiveUserRoles(t *testing.T, blobs *storage.Memory, name string) map[string]string {
	t.Helper()
	raw, err := blobs.Get(context.Background(), "backups/"+name)
	if err != nil {
		t.Fatal(err)
	}
	var file backupFileView
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, u := range file.Panel.Users {
		roles[u["username"]] = u["role"]
		if u["tenants"] != file.Tenant {
			t.Fatalf("user %s recorded tenants %q, want %s", u["username"], u["tenants"], file.Tenant)
		}
	}
	return roles
}

func seedOwnerAccounts(t *testing.T, env *testAuthEnv, m *meta.Store, panelRows bool) {
	t.Helper()
	ctx := context.Background()
	for _, u := range ownerUsers {
		if _, err := env.users.UpsertUser(ctx, u.email, u.user, u.role, "password-1234"); err != nil {
			t.Fatal(err)
		}
		if panelRows {
			if err := m.PutUser(ctx, u.user, u.name, u.role); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTenantBackupIncludesEmailMembership(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	ownerDatasets(t, svc)
	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	_, p, env := newTestPanel(t, svc, m, panel.Config{Media: st, Backups: blobs, Tenancy: ownerTenancy(t)})
	seedOwnerAccounts(t, env, m, true)
	// No profile rows, as after adminity:make-user: the email lives in the auth store.

	want := map[string]map[string]string{
		"org-a": {"alice": "editor", "shared": "editor", "ops": "admin"},
		"org-b": {"bob": "viewer", "shared": "editor", "ops": "admin"},
	}
	for _, tenant := range ownerTenancy(t).All(ctx) {
		bk, err := p.CreateBackup(p.WithTenant(ctx, tenant), "manual")
		if err != nil {
			t.Fatal(err)
		}
		got := archiveUserRoles(t, blobs, bk.Name)
		if len(got) != len(want[tenant.ID]) {
			t.Fatalf("%s: users %v, want %v", tenant.ID, got, want[tenant.ID])
		}
		for user, role := range want[tenant.ID] {
			if got[user] != role {
				t.Fatalf("%s: user %s role %q, want %q (users %v)", tenant.ID, user, got[user], role, got)
			}
		}
	}
	scheduled, err := p.CreateTenantBackups(ctx, "scheduled")
	if err != nil {
		t.Fatal(err)
	}
	for _, bk := range scheduled {
		got := archiveUserRoles(t, blobs, bk.Name)
		if _, ok := got["ops"]; !ok {
			t.Fatalf("scheduled %s: ops missing: %v", bk.TenantID, got)
		}
	}
}

func TestTenantBackupEmailMembershipRoundTripCleanInstall(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	ownerDatasets(t, svc)
	srcMeta := openMeta(t, ":memory:")
	srcBlobs := storage.NewMemory()
	_, src, srcEnv := newTestPanel(t, svc, srcMeta, panel.Config{Media: st, Backups: srcBlobs, Tenancy: ownerTenancy(t)})
	seedOwnerAccounts(t, srcEnv, srcMeta, true)

	type archive struct {
		tenant panel.Tenant
		name   string
		raw    []byte
	}
	var archives []archive
	for _, tenant := range ownerTenancy(t).All(ctx) {
		bk, err := src.CreateBackup(src.WithTenant(ctx, tenant), "manual")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := srcBlobs.Get(ctx, "backups/"+bk.Name)
		if err != nil {
			t.Fatal(err)
		}
		archives = append(archives, archive{tenant, bk.Name, raw})
	}

	// Clean install: empty panel metadata, same tenants.json, auth accounts present.
	dstCore := openCore(t)
	dstSvc := service.NewCoreService(dstCore, dstCore, dstCore, dstCore, dstCore)
	ownerDatasets(t, dstSvc)
	dstMeta := openMeta(t, ":memory:")
	dstBlobs := storage.NewMemory()
	_, dst, dstEnv := newTestPanel(t, dstSvc, dstMeta, panel.Config{Media: dstCore, Backups: dstBlobs, Tenancy: ownerTenancy(t)})
	seedOwnerAccounts(t, dstEnv, dstMeta, false)

	for _, a := range archives {
		if err := dstBlobs.Put(ctx, "backups/"+a.name, a.raw); err != nil {
			t.Fatal(err)
		}
		if _, err := dst.RestoreBackupReport(dst.WithTenant(ctx, a.tenant), a.name); err != nil {
			t.Fatalf("restore %s: %v", a.tenant.ID, err)
		}
	}
	users, err := dstMeta.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, u := range users {
		got[u["username"]] = u["role"]
	}
	for _, u := range ownerUsers {
		if got[u.user] != u.role {
			t.Fatalf("after restore user %s role %q, want %q (users %v)", u.user, got[u.user], u.role, got)
		}
	}
}

func TestRestoreCleanInstallRejectsSpoofedArchiveEmail(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	ownerDatasets(t, svc)
	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	_, p, env := newTestPanel(t, svc, m, panel.Config{Media: st, Backups: blobs, Tenancy: ownerTenancy(t)})
	seedOwnerAccounts(t, env, m, true)
	orgA := panel.Tenant{ID: "org-a", Name: "Org A", Datasets: []string{"sales_org_a"}}
	bk, err := p.CreateBackup(p.WithTenant(ctx, orgA), "manual")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := blobs.Get(ctx, "backups/"+bk.Name)
	if err != nil {
		t.Fatal(err)
	}
	var file backupFileView
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	file.Panel.Users = append(file.Panel.Users, map[string]string{"username": "mallory", "name": "Mallory", "role": "admin"})
	file.Panel.Profiles = append(file.Panel.Profiles, meta.Profile{Username: "mallory", DisplayName: "Mallory", Email: "ops@example.com"})
	sum, err := checksumBackupView(file.backupPayloadView)
	if err != nil {
		t.Fatal(err)
	}
	file.SHA256 = sum
	rewritten, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}

	dstCore := openCore(t)
	dstSvc := service.NewCoreService(dstCore, dstCore, dstCore, dstCore, dstCore)
	ownerDatasets(t, dstSvc)
	dstMeta := openMeta(t, ":memory:")
	dstBlobs := storage.NewMemory()
	_, dst, dstEnv := newTestPanel(t, dstSvc, dstMeta, panel.Config{Media: dstCore, Backups: dstBlobs, Tenancy: ownerTenancy(t)})
	seedOwnerAccounts(t, dstEnv, dstMeta, false)
	if err := dstBlobs.Put(ctx, "backups/"+bk.Name, rewritten); err != nil {
		t.Fatal(err)
	}
	report, err := dst.RestoreBackupReport(dst.WithTenant(ctx, orgA), bk.Name)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	found := false
	for _, msg := range report.Mismatches {
		if msg == "skipped user mallory: no account on this installation; create it with `adminity:make-user` and run the restore again" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected skipped mallory, got %#v", report.Mismatches)
	}
	users, err := dstMeta.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, u := range users {
		got[u["username"]] = u["role"]
	}
	if _, ok := got["mallory"]; ok {
		t.Fatalf("spoofed user mallory was restored: %v", got)
	}
	if got["ops"] != "admin" || got["alice"] != "editor" || got["shared"] != "editor" {
		t.Fatalf("org-a members not restored with their roles: %v", got)
	}
	if _, ok := got["bob"]; ok {
		t.Fatalf("bob from org-b was restored into org-a: %v", got)
	}
	profiles, err := dstMeta.Profiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range profiles {
		if strings.EqualFold(pr.Username, "mallory") {
			t.Fatalf("spoofed profile mallory was restored: %+v", pr)
		}
	}
}
