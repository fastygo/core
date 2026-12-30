package panel

import (
	"context"
	"testing"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

// Snapshot export/apply and sync are not tenant-filtered by fastygo/server, so a principal
// acting inside a tenant must never hold snapshot capabilities, even as admin.
func TestSnapshotCapsDeniedToTenantPrincipals(t *testing.T) {
	admin := meta.Session{UserID: "a", Username: "a", Role: "admin"}
	for _, col := range []string{"team_id", ""} {
		p := &Panel{cfg: Config{Tenancy: &Tenancy{Column: col}}}
		ctx := context.WithValue(context.Background(), tenantKey{}, &tenantScope{column: col, current: Tenant{ID: "alpha"}})
		pr := p.Principal(ctx, admin)
		for _, c := range []domain.Capability{domain.CapSnapshotRead, domain.CapSnapshotWrite} {
			if pr.Has(c) {
				t.Errorf("column %q: tenant admin principal has %s", col, c)
			}
			if domain.CanOn(pr, "shared", c) {
				t.Errorf("column %q: tenant admin principal has %s on dataset", col, c)
			}
		}
		if !pr.Has(domain.CapRecordsRead) {
			t.Errorf("column %q: tenant admin lost records.read", col)
		}
		if col != "" && domain.PrincipalTenant(pr) != "alpha" {
			t.Errorf("column tenancy: principal tenant = %q, want alpha", domain.PrincipalTenant(pr))
		}
		// Without an active tenant the principal is not a tenant principal.
		if plain := p.Principal(context.Background(), admin); !plain.Has(domain.CapSnapshotRead) {
			t.Errorf("column %q: principal outside a tenant lost snapshot.read", col)
		}
	}
	p := &Panel{}
	ctx := context.WithValue(context.Background(), tenantKey{}, &tenantScope{current: Tenant{ID: "alpha"}})
	if !p.Principal(ctx, admin).Has(domain.CapSnapshotRead) {
		t.Error("panel without tenancy lost snapshot.read")
	}
}
