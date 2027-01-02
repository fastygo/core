package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fastygo/core/meta"
)

// scopeBackupIdentity limits users, profiles and roles in a tenant backup to the
// members of that tenant. Membership comes from Tenancy.Of, which matches the
// username or the profile email. A shared member is included in each tenant they
// belong to. Roles are the roles assigned to those members and are stored for
// reference only. When tenancy is disabled, the global lists are kept.
func (p *Panel) scopeBackupIdentity(ctx context.Context, tid string, roles []meta.Role, users []map[string]string, profiles []meta.Profile) ([]meta.Role, []map[string]string, []meta.Profile, error) {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Of == nil {
		return roles, users, profiles, nil
	}
	emailByUser := map[string]string{}
	for _, pr := range profiles {
		emailByUser[strings.ToLower(pr.Username)] = pr.Email
	}
	member := map[string]bool{}
	keptUsers := make([]map[string]string, 0, len(users))
	for _, u := range users {
		username := u["username"]
		email := emailByUser[strings.ToLower(username)]
		if !p.sessionInTenant(ctx, tid, username, email) {
			continue
		}
		cp := make(map[string]string, len(u)+1)
		for k, v := range u {
			cp[k] = v
		}
		// Record only this archive's tenant, not the member's other organizations.
		cp["tenants"] = tid
		member[strings.ToLower(username)] = true
		keptUsers = append(keptUsers, cp)
	}
	keptProfiles := make([]meta.Profile, 0, len(profiles))
	for _, pr := range profiles {
		if member[strings.ToLower(pr.Username)] || p.sessionInTenant(ctx, tid, pr.Username, pr.Email) {
			keptProfiles = append(keptProfiles, pr)
		}
	}
	assigned := map[string]bool{}
	for _, u := range keptUsers {
		for _, role := range meta.SplitRoles(u["role"]) {
			assigned[role] = true
		}
	}
	keptRoles := make([]meta.Role, 0, len(roles))
	for _, r := range roles {
		if assigned[r.Name] {
			keptRoles = append(keptRoles, r)
		}
	}
	return keptRoles, keptUsers, keptProfiles, nil
}

func (p *Panel) sessionInTenant(ctx context.Context, tid, username, email string) bool {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Of == nil {
		return true
	}
	for _, t := range p.cfg.Tenancy.Of(ctx, meta.Session{Username: username, Email: email}) {
		if t.ID == tid {
			return true
		}
	}
	return false
}

func roleDiffers(a, b meta.Role) bool {
	if a.Label != b.Label {
		return true
	}
	aj, _ := json.Marshal(a.Grants)
	bj, _ := json.Marshal(b.Grants)
	return string(aj) != string(bj)
}

func profileDiffers(a, b meta.Profile) bool {
	return a.DisplayName != b.DisplayName || a.Email != b.Email || a.Locale != b.Locale || a.Timezone != b.Timezone
}

// restoreGlobalIdentity applies archived users, roles and profiles.
// With tenancy enabled, existing global rows are never overwritten: only missing
// rows are inserted, and differences are listed in mismatches. Users and profiles
// that are not members of the tenant being restored are ignored.
// Without tenancy, the previous overwrite behavior is kept so a single-tenant
// restore still returns profiles and roles to the backup.
func (p *Panel) restoreGlobalIdentity(ctx context.Context, tid string, bk backupFile) ([]string, error) {
	scoped := p.cfg.Tenancy != nil && p.cfg.Tenancy.Of != nil
	var mismatches []string

	existingRoles, err := p.meta.Roles(ctx)
	if err != nil {
		return nil, err
	}
	roleByName := map[string]meta.Role{}
	for _, r := range existingRoles {
		roleByName[r.Name] = r
	}
	existingUsers, err := p.meta.Users(ctx)
	if err != nil {
		return nil, err
	}
	userByName := map[string]map[string]string{}
	for _, u := range existingUsers {
		userByName[strings.ToLower(u["username"])] = u
	}
	existingProfiles, err := p.meta.Profiles(ctx)
	if err != nil {
		return nil, err
	}
	profileByName := map[string]meta.Profile{}
	for _, pr := range existingProfiles {
		profileByName[strings.ToLower(pr.Username)] = pr
	}

	allowedUser := func(username, email string) bool {
		if !scoped {
			return true
		}
		return p.sessionInTenant(ctx, tid, username, email)
	}

	emailByUser := map[string]string{}
	for _, pr := range bk.Panel.Profiles {
		emailByUser[strings.ToLower(pr.Username)] = pr.Email
	}
	for _, pr := range existingProfiles {
		if _, ok := emailByUser[strings.ToLower(pr.Username)]; !ok {
			emailByUser[strings.ToLower(pr.Username)] = pr.Email
		}
	}

	for _, role := range bk.Panel.Roles {
		cur, exists := roleByName[role.Name]
		if !scoped {
			if err := p.meta.PutRole(ctx, role); err != nil {
				return nil, err
			}
			continue
		}
		if !exists {
			if err := p.meta.PutRole(ctx, role); err != nil {
				return nil, err
			}
			continue
		}
		if roleDiffers(cur, role) {
			mismatches = append(mismatches, fmt.Sprintf("role %s differs from the backup and was left unchanged", role.Name))
		}
	}

	for _, u := range bk.Panel.Users {
		username := u["username"]
		email := emailByUser[strings.ToLower(username)]
		if !allowedUser(username, email) {
			continue
		}
		cur, exists := userByName[strings.ToLower(username)]
		if !scoped {
			if err := p.meta.PutUser(ctx, username, u["name"], u["role"]); err != nil {
				return nil, err
			}
			continue
		}
		if !exists {
			if err := p.meta.PutUser(ctx, username, u["name"], u["role"]); err != nil {
				return nil, err
			}
			continue
		}
		if cur["name"] != u["name"] || cur["role"] != u["role"] {
			mismatches = append(mismatches, fmt.Sprintf("user %s differs from the backup and was left unchanged", username))
		}
	}

	for _, pr := range bk.Panel.Profiles {
		if !allowedUser(pr.Username, pr.Email) {
			continue
		}
		cur, exists := profileByName[strings.ToLower(pr.Username)]
		if !scoped {
			if err := p.meta.PutProfile(ctx, pr); err != nil {
				return nil, err
			}
			continue
		}
		if !exists {
			if err := p.meta.PutProfile(ctx, pr); err != nil {
				return nil, err
			}
			continue
		}
		if profileDiffers(cur, pr) {
			mismatches = append(mismatches, fmt.Sprintf("profile %s differs from the backup and was left unchanged", pr.Username))
		}
	}
	return mismatches, nil
}
