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

func TestRestoreIgnoresArchiveEmailForUnknownUser(t *testing.T) {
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
		"alice":              {"org-a"},
		"alice@example.test": {"org-a"},
		"bob":                {"org-b"},
		"bob@example.test":   {"org-b"},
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
				if len(ids) == 0 && s.Email != "" {
					ids = memberships[s.Email]
				}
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
	if err := m.PutUser(ctx, "alice", "Alice", "editor"); err != nil {
		t.Fatal(err)
	}
	if err := m.PutProfile(ctx, meta.Profile{Username: "alice", DisplayName: "Alice", Email: "alice@example.test"}); err != nil {
		t.Fatal(err)
	}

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
	file.Panel.Profiles = append(file.Panel.Profiles, meta.Profile{Username: "mallory", DisplayName: "Mallory", Email: "alice@example.test"})
	sum, err := checksumBackupView(file.backupPayloadView)
	if err != nil {
		t.Fatal(err)
	}
	file.SHA256 = sum
	rewritten, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := blobs.Put(ctx, "backups/"+bk.Name, rewritten); err != nil {
		t.Fatal(err)
	}

	report, err := p.RestoreBackupReport(p.WithTenant(ctx, orgA), bk.Name)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	found := false
	for _, m := range report.Mismatches {
		if m == "skipped user mallory: no account on this installation; create it with `adminity:make-user` and run the restore again" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected skipped mallory in mismatches, got %#v", report.Mismatches)
	}
	users, err := m.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if u["username"] == "mallory" {
			t.Fatalf("unknown user mallory was added from an archive email: %+v", u)
		}
	}
	profiles, err := m.Profiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range profiles {
		if pr.Username == "mallory" {
			t.Fatalf("unknown profile mallory was added from an archive email: %+v", pr)
		}
	}
}
