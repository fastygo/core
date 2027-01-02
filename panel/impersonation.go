package panel

import (
	"context"
	"slices"
	"strings"

	"github.com/fastygo/core/meta"
)

// impersonationDenied returns why an actor may not impersonate a target, or an
// empty string when allowed. actorTenants limits the organizations in which the
// actor may start the impersonation; on later requests it contains every
// organization the actor can currently access.
func (p *Panel) impersonationDenied(ctx context.Context, actorRole, target, targetRole string, actorTenants []string) string {
	if IsOps(actorRole) {
		return ""
	}
	if !hasRole(actorRole, RoleAdmin) {
		return "Your role may not use this plugin."
	}
	if IsOps(targetRole) {
		return "You may not impersonate a platform operator."
	}
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Of == nil {
		return ""
	}
	email := p.userEmailMap(ctx)[strings.ToLower(strings.TrimSpace(target))]
	tenants := p.cfg.Tenancy.Of(ctx, meta.Session{Username: target, Email: email, Role: targetRole})
	for _, t := range tenants {
		if slices.Contains(actorTenants, t.ID) {
			return ""
		}
	}
	return "You may only impersonate users in your active organization."
}
