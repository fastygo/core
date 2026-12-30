package panel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/fastygo/core/meta"
)

const mcpKeyPrefix = "fmk_"

var validMCPScopes = map[string]bool{
	"records.read":  true,
	"records.write": true,
	"pii.read":      true,
	"modules.call":  true,
}

type mcpScopesKey struct{}

// mcpSecretBytes gives every new key a 256-bit secret.
const mcpSecretBytes = 32

func mcpRandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func mcpDigestMatches(token, stored string) bool {
	return subtle.ConstantTimeCompare([]byte(hashMCPToken(token)), []byte(stored)) == 1
}

func hashMCPToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func mcpScopesOf(ctx context.Context) ([]string, bool) {
	sc, ok := ctx.Value(mcpScopesKey{}).([]string)
	return sc, ok
}

func mcpKeyHasScope(ctx context.Context, scope string) bool {
	sc, ok := mcpScopesOf(ctx)
	if !ok {
		return true
	}
	return contains(sc, scope)
}

func (p *Panel) authMCPBearer(r *http.Request) (meta.Session, []string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) < 8 || !strings.EqualFold(auth[:7], "Bearer ") {
		return meta.Session{}, nil, false
	}
	token := strings.TrimSpace(auth[7:])
	if token == "" || !strings.HasPrefix(token, mcpKeyPrefix) {
		return meta.Session{}, nil, false
	}
	var k meta.MCPKey
	var err error
	body := strings.TrimPrefix(token, mcpKeyPrefix)
	if strings.Contains(body, ".") {
		pub, secret, _ := strings.Cut(body, ".")
		if !isLowerHex(pub, 16) || !isLowerHex(secret, mcpSecretBytes*2) {
			return meta.Session{}, nil, false
		}
		k, err = p.meta.FindMCPKeyByPrefix(r.Context(), mcpKeyPrefix+pub)
	} else {
		// Keys issued before public prefixes existed have no separator.
		k, err = p.meta.FindMCPKeyByDigest(r.Context(), hashMCPToken(token))
		if err == nil && k.Prefix != "" {
			return meta.Session{}, nil, false
		}
	}
	if err != nil {
		_ = mcpDigestMatches(token, hashMCPToken(""))
		return meta.Session{}, nil, false
	}
	if !mcpDigestMatches(token, k.Digest) {
		return meta.Session{}, nil, false
	}
	if k.RevokedAt != nil || time.Now().UTC().After(k.ExpiresAt) {
		return meta.Session{}, nil, false
	}
	_ = p.meta.TouchMCPKey(r.Context(), k.ID)
	s := meta.Session{
		UserID:   k.UserID,
		Username: k.UserID,
		Name:     k.Owner,
		Role:     k.Role,
		TenantID: k.TenantID,
	}
	return s, k.Scopes, true
}

func (p *Panel) roleHasAnyPII(ctx context.Context, roleName string) bool {
	if roleName == "admin" {
		return true
	}
	r, ok := p.role(ctx, roleName)
	if !ok {
		return false
	}
	for _, ops := range r.Grants {
		if contains(ops, "*") || contains(ops, "pii") {
			return true
		}
	}
	return false
}

func (p *Panel) handleMCPKeysList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	keys, err := p.meta.ListMCPKeys(r.Context(), activeTenantID(r.Context()))
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (p *Panel) handleMCPKeyCreate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	var body struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		ExpiresInDays int      `json:"expiresInDays"`
		AllowPII      *bool    `json:"allowPii"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeFieldErrs(w, map[string]string{"name": "required"})
		return
	}
	scopes := []string{}
	seen := map[string]bool{}
	for _, sc := range body.Scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" || seen[sc] {
			continue
		}
		if !validMCPScopes[sc] {
			writeFieldErrs(w, map[string]string{"scopes": "invalid"})
			return
		}
		seen[sc] = true
		scopes = append(scopes, sc)
	}
	if body.AllowPII != nil {
		if *body.AllowPII {
			if len(scopes) == 0 {
				scopes = append(scopes, "records.read")
			}
			if !contains(scopes, "pii.read") {
				scopes = append(scopes, "pii.read")
			}
		} else if contains(scopes, "pii.read") {
			writeFieldErrs(w, map[string]string{"scopes": "pii.read requires explicit opt-in"})
			return
		}
	}
	if len(scopes) == 0 {
		scopes = []string{"records.read"}
	}
	if contains(scopes, "pii.read") && !p.roleHasAnyPII(r.Context(), s.Role) {
		writeErr(w, http.StatusForbidden, "forbidden", "Your role cannot grant pii.read.")
		return
	}
	days := body.ExpiresInDays
	if days <= 0 {
		days = 90
	}
	if days > 365 {
		writeFieldErrs(w, map[string]string{"expiresInDays": "max 365"})
		return
	}
	publicPrefix := mcpKeyPrefix + mcpRandomHex(8)
	secret := mcpRandomHex(mcpSecretBytes)
	token := publicPrefix + "." + secret
	now := time.Now().UTC()
	userID := s.Username
	if userID == "" {
		userID = s.UserID
	}
	owner := s.Name
	if owner == "" {
		owner = userID
	}
	k := meta.MCPKey{
		ID:        "mcpk_" + randomToken(8),
		TenantID:  activeTenantID(r.Context()),
		Name:      name,
		UserID:    userID,
		Owner:     owner,
		Role:      s.Role,
		Digest:    hashMCPToken(token),
		Prefix:    publicPrefix,
		Ending:    token[len(token)-4:],
		Scopes:    scopes,
		ExpiresAt: now.AddDate(0, 0, days),
		CreatedAt: now,
	}
	if err := p.meta.PutMCPKey(r.Context(), k); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": k, "token": token})
}

func (p *Panel) handleMCPKeyRevoke(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	if err := p.meta.RevokeMCPKey(r.Context(), activeTenantID(r.Context()), r.PathValue("id")); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
