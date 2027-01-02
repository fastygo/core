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
	// Use the email login uses (the auth account email), not only the profile.
	emailByUser := p.installationEmails(ctx, profiles)
	member := map[string]bool{}
	keptUsers := make([]map[string]string, 0, len(users))
	for _, u := range users {
		username := u["username"]
		email := emailByUser[membershipKey(username)]
		if !p.sessionInTenant(ctx, tid, username, email) {
			continue
		}
		cp := make(map[string]string, len(u)+1)
		for k, v := range u {
			cp[k] = v
		}
		// Record only this archive's tenant, not the member's other organizations.
		cp["tenants"] = tid
		member[membershipKey(username)] = true
		keptUsers = append(keptUsers, cp)
	}
	keptProfiles := make([]meta.Profile, 0, len(profiles))
	for _, pr := range profiles {
		email := pr.Email
		if known := emailByUser[membershipKey(pr.Username)]; known != "" {
			email = known
		}
		if member[membershipKey(pr.Username)] || p.sessionInTenant(ctx, tid, pr.Username, email) {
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

	// installEmail is the email stored by this installation, never the archive.
	// The archive checksum is not a signature, so an edited archive must not be
	// able to choose the email used for a membership check.
	installEmail := p.installationEmails(ctx, existingProfiles)
	knownAccount := p.installationAccounts(ctx)
	for _, pr := range existingProfiles {
		knownAccount[membershipKey(pr.Username)] = true
	}

	// allowRestore decides whether an archived user or profile may be applied.
	// Membership is checked with the email stored by this installation, the same
	// email login uses. A user who has no panel row yet is still matched by email
	// when this installation already has an auth account for that login.
	// An unknown login is matched by login only, so an archive email cannot add it.
	allowRestore := func(username string, exists bool) bool {
		if !scoped {
			return true
		}
		key := membershipKey(username)
		if exists || knownAccount[key] {
			return p.sessionInTenant(ctx, tid, username, installEmail[key])
		}
		return p.sessionInTenant(ctx, tid, username, "")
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
		cur, exists := userByName[strings.ToLower(username)]
		if !allowRestore(username, exists) {
			mismatches = append(mismatches, skipMembershipReason(username, exists))
			continue
		}
		if !scoped || !exists {
			if err := p.meta.PutUser(ctx, username, u["name"], u["role"]); err != nil {
				return nil, err
			}
			if u["role"] != "" {
				if err := p.meta.SyncAuthUserRoles(ctx, username, u["role"]); err != nil {
					return nil, err
				}
			}
			continue
		}
		if cur["name"] != u["name"] || cur["role"] != u["role"] {
			mismatches = append(mismatches, fmt.Sprintf("user %s differs from the backup and was left unchanged", username))
		}
	}

	for _, pr := range bk.Panel.Profiles {
		_, userExists := userByName[strings.ToLower(pr.Username)]
		cur, exists := profileByName[strings.ToLower(pr.Username)]
		if !allowRestore(pr.Username, userExists || exists) {
			reason := skipMembershipReason(pr.Username, userExists || exists)
			seen := false
			for _, m := range mismatches {
				if m == reason {
					seen = true
					break
				}
			}
			if !seen {
				mismatches = append(mismatches, reason)
			}
			continue
		}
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

func skipMembershipReason(username string, exists bool) string {
	if exists {
		return "skipped user " + username + ": no membership in tenants.json for this tenant"
	}
	return "skipped user " + username + ": no account on this installation; create it with `adminity:make-user` and run the restore again"
}

func membershipKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// installationEmails maps a normalized login to the email used at sign-in.
// The auth account email wins over the profile email, matching sessionFromContext.
// Profile emails fill in only when the auth store has no email for that login.
func (p *Panel) installationEmails(ctx context.Context, profiles []meta.Profile) map[string]string {
	emails := map[string]string{}
	for _, pr := range profiles {
		if pr.Email == "" {
			continue
		}
		emails[membershipKey(pr.Username)] = pr.Email
	}
	if p.cfg.Users == nil {
		return emails
	}
	authUsers, err := p.cfg.Users.ListUsers(ctx)
	if err != nil {
		return emails
	}
	for _, au := range authUsers {
		if au.Email == "" {
			continue
		}
		emails[membershipKey(au.Email)] = au.Email
		if au.Name != "" {
			emails[membershipKey(au.Name)] = au.Email
		}
	}
	return emails
}

// installationAccounts reports logins this installation already knows in the auth store.
func (p *Panel) installationAccounts(ctx context.Context) map[string]bool {
	known := map[string]bool{}
	if p.cfg.Users == nil {
		return known
	}
	authUsers, err := p.cfg.Users.ListUsers(ctx)
	if err != nil {
		return known
	}
	for _, au := range authUsers {
		login := au.Name
		if login == "" {
			login = au.Email
		}
		if login != "" {
			known[membershipKey(login)] = true
		}
	}
	return known
}
