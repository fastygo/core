package panel_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

func TestTenantBackupsKeepOnlyOrgMembers(t *testing.T) {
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
	all := []panel.Tenant{orgA, orgB}
	memberships := map[string][]string{
		"alice":  {"org-a"},
		"bob":    {"org-b"},
		"shared": {"org-a", "org-b"},
	}
	m := openMeta(t, ":memory:")
	blobs := storage.NewMemory()
	_, p, _ := newTestPanel(t, svc, m, panel.Config{
		Media:   st,
		Backups: blobs,
		Dev:     true,
		Tenancy: &panel.Tenancy{
			Label: "Organization",
			All:   func(_ context.Context) []panel.Tenant { return all },
			Of: func(_ context.Context, s meta.Session) []panel.Tenant {
				ids := memberships[s.Username]
				var out []panel.Tenant
				for _, id := range ids {
					if id == "org-a" {
						out = append(out, orgA)
					}
					if id == "org-b" {
						out = append(out, orgB)
					}
				}
				return out
			},
		},
	})

	for _, u := range []struct{ user, name, role string }{
		{"alice", "Alice", "editor"},
		{"bob", "Bob", "viewer"},
		{"shared", "Shared", "editor"},
	} {
		if err := m.PutUser(ctx, u.user, u.name, u.role); err != nil {
			t.Fatal(err)
		}
		if err := m.PutProfile(ctx, meta.Profile{Username: u.user, DisplayName: u.name, Email: u.user + "@example.test"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.PutRole(ctx, meta.Role{Name: "editor", Label: "Editor", Grants: map[string][]string{"sales/deals": {"read", "write"}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.PutRole(ctx, meta.Role{Name: "viewer", Label: "Viewer", Grants: map[string][]string{"sales/deals": {"read"}}}); err != nil {
		t.Fatal(err)
	}

	check := func(kind string, backups []meta.Backup) {
		t.Helper()
		byTenant := map[string]meta.Backup{}
		for _, bk := range backups {
			byTenant[bk.TenantID] = bk
		}
		for _, tc := range []struct {
			tenant string
			want   map[string]bool
			roles  map[string]bool
		}{
			{"org-a", map[string]bool{"alice": true, "shared": true}, map[string]bool{"editor": true}},
			{"org-b", map[string]bool{"bob": true, "shared": true}, map[string]bool{"editor": true, "viewer": true}},
		} {
			bk, ok := byTenant[tc.tenant]
			if !ok {
				t.Fatalf("%s: missing backup for %s", kind, tc.tenant)
			}
			raw, err := blobs.Get(ctx, "backups/"+bk.Name)
			if err != nil {
				t.Fatal(err)
			}
			var file backupFileView
			if err := json.Unmarshal(raw, &file); err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, u := range file.Panel.Users {
				got[u["username"]] = true
				if u["tenants"] != tc.tenant {
					t.Fatalf("%s %s: user %s membership %q, want only %s", kind, tc.tenant, u["username"], u["tenants"], tc.tenant)
				}
			}
			if len(got) != len(tc.want) {
				t.Fatalf("%s %s: users %v, want %v", kind, tc.tenant, got, tc.want)
			}
			for name := range tc.want {
				if !got[name] {
					t.Fatalf("%s %s: missing member %s in %v", kind, tc.tenant, name, got)
				}
			}
			profiles := map[string]bool{}
			for _, pr := range file.Panel.Profiles {
				profiles[pr.Username] = true
			}
			for name := range tc.want {
				if !profiles[name] {
					t.Fatalf("%s %s: missing profile %s", kind, tc.tenant, name)
				}
			}
			for name := range profiles {
				if !tc.want[name] {
					t.Fatalf("%s %s: profile %s leaked", kind, tc.tenant, name)
				}
			}
			roles := map[string]bool{}
			for _, r := range file.Panel.Roles {
				roles[r.Name] = true
			}
			for name := range roles {
				if !tc.roles[name] {
					t.Fatalf("%s %s: unexpected role %s in %v", kind, tc.tenant, name, roles)
				}
			}
			for name := range tc.roles {
				if !roles[name] {
					t.Fatalf("%s %s: missing role %s", kind, tc.tenant, name)
				}
			}
		}
	}

	manualA, err := p.CreateBackup(p.WithTenant(ctx, orgA), "manual")
	if err != nil {
		t.Fatal(err)
	}
	manualB, err := p.CreateBackup(p.WithTenant(ctx, orgB), "manual")
	if err != nil {
		t.Fatal(err)
	}
	check("manual", []meta.Backup{manualA, manualB})

	scheduled, err := p.CreateTenantBackups(ctx, "scheduled")
	if err != nil {
		t.Fatal(err)
	}
	check("scheduled", scheduled)

	// Change bob and the shared editor role after the org-a backup, then restore org-a.
	if err := m.PutUser(ctx, "bob", "Bob Current", "viewer"); err != nil {
		t.Fatal(err)
	}
	if err := m.PutProfile(ctx, meta.Profile{Username: "bob", DisplayName: "Bob Current", Email: "bob@example.test", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PutRole(ctx, meta.Role{Name: "editor", Label: "Editor current", Grants: map[string][]string{"sales/deals": {"read"}}}); err != nil {
		t.Fatal(err)
	}

	raw, err := blobs.Get(ctx, "backups/"+manualA.Name)
	if err != nil {
		t.Fatal(err)
	}
	var file backupFileView
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	file.Panel.Users = append(file.Panel.Users, map[string]string{"username": "bob", "name": "Bob Archived", "role": "editor"})
	file.Panel.Profiles = append(file.Panel.Profiles, meta.Profile{Username: "bob", DisplayName: "Bob Archived", Email: "bob@example.test"})
	for i := range file.Panel.Roles {
		if file.Panel.Roles[i].Name == "editor" {
			file.Panel.Roles[i].Label = "Editor archived"
			file.Panel.Roles[i].Grants = map[string][]string{"sales/deals": {"read", "write", "delete"}}
		}
	}
	sum, err := checksumBackupView(file.backupPayloadView)
	if err != nil {
		t.Fatal(err)
	}
	file.SHA256 = sum
	rewritten, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := blobs.Put(ctx, "backups/"+manualA.Name, rewritten); err != nil {
		t.Fatal(err)
	}

	report, err := p.RestoreBackupReport(p.WithTenant(ctx, orgA), manualA.Name)
	if err != nil {
		t.Fatalf("restore org-a: %v", err)
	}
	role, err := m.UserRole(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if role != "viewer" {
		t.Fatalf("bob role changed to %q", role)
	}
	users, err := m.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if u["username"] == "bob" && u["name"] != "Bob Current" {
			t.Fatalf("bob name changed to %q", u["name"])
		}
	}
	prof, err := m.GetProfile(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if prof.DisplayName != "Bob Current" || prof.Timezone != "UTC" {
		t.Fatalf("bob profile changed: %+v", prof)
	}
	roles, err := m.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range roles {
		if r.Name == "editor" {
			if r.Label != "Editor current" {
				t.Fatalf("editor role label changed to %q", r.Label)
			}
			if len(r.Grants["sales/deals"]) != 1 || r.Grants["sales/deals"][0] != "read" {
				t.Fatalf("editor grants changed: %+v", r.Grants)
			}
		}
	}
	if len(report.Mismatches) == 0 {
		t.Fatalf("expected restore mismatches to be reported")
	}
}
