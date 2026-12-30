package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// MCPKey is a scoped, hashed-at-rest API key for JSON-RPC MCP assistants.
// The raw token is never stored and Digest is never serialized to JSON.
type MCPKey struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"-"`
	Name       string     `json:"name"`
	UserID     string     `json:"userId"`
	Owner      string     `json:"owner"`
	Role       string     `json:"role"`
	Digest     string     `json:"-"`
	Ending     string     `json:"ending"`
	Scopes     []string   `json:"scopes"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// PutMCPKey inserts a new MCP API key.
func (s *Store) PutMCPKey(ctx context.Context, k MCPKey) error {
	sc, err := json.Marshal(k.Scopes)
	if err != nil {
		return err
	}
	created := k.CreatedAt.Unix()
	if created == 0 {
		created = time.Now().UTC().Unix()
	}
	_, err = s.exec(ctx, `INSERT INTO mcp_keys (id, tenant_id, name, user_id, owner, role, digest, ending, scopes, expires_at, last_used_at, revoked_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?)`,
		k.ID, normTenant(k.TenantID), k.Name, k.UserID, k.Owner, k.Role, k.Digest, k.Ending, string(sc), k.ExpiresAt.UTC().Unix(), created)
	return err
}

func scanMCPKey(scan func(dest ...any) error) (MCPKey, error) {
	var k MCPKey
	var sc string
	var exp, last, rev, created int64
	if err := scan(&k.ID, &k.TenantID, &k.Name, &k.UserID, &k.Owner, &k.Role, &k.Digest, &k.Ending, &sc, &exp, &last, &rev, &created); err != nil {
		return MCPKey{}, err
	}
	_ = json.Unmarshal([]byte(sc), &k.Scopes)
	if k.Scopes == nil {
		k.Scopes = []string{}
	}
	k.ExpiresAt = time.Unix(exp, 0).UTC()
	k.CreatedAt = time.Unix(created, 0).UTC()
	if last > 0 {
		t := time.Unix(last, 0).UTC()
		k.LastUsedAt = &t
	}
	if rev > 0 {
		t := time.Unix(rev, 0).UTC()
		k.RevokedAt = &t
	}
	return k, nil
}

// ListMCPKeys lists all MCP API keys for a tenant, newest first.
func (s *Store) ListMCPKeys(ctx context.Context, tenantID string) ([]MCPKey, error) {
	rows, err := s.query(ctx, `SELECT id, tenant_id, name, user_id, owner, role, digest, ending, scopes, expires_at, last_used_at, revoked_at, created_at FROM mcp_keys WHERE tenant_id = ? ORDER BY created_at DESC, id DESC`, normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPKey{}
	for rows.Next() {
		k, err := scanMCPKey(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// FindMCPKeyByDigest looks up an MCP API key by its SHA-256 hex digest.
func (s *Store) FindMCPKeyByDigest(ctx context.Context, digest string) (MCPKey, error) {
	row := s.queryRow(ctx, `SELECT id, tenant_id, name, user_id, owner, role, digest, ending, scopes, expires_at, last_used_at, revoked_at, created_at FROM mcp_keys WHERE digest = ?`, digest)
	k, err := scanMCPKey(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return MCPKey{}, ErrNotFound
	}
	return k, err
}

// TouchMCPKey records the last time a key was used.
func (s *Store) TouchMCPKey(ctx context.Context, id string) error {
	_, err := s.exec(ctx, `UPDATE mcp_keys SET last_used_at = ? WHERE id = ?`, time.Now().UTC().Unix(), id)
	return err
}

// RevokeMCPKey marks an MCP API key revoked in a tenant.
func (s *Store) RevokeMCPKey(ctx context.Context, tenantID, id string) error {
	res, err := s.exec(ctx, `UPDATE mcp_keys SET revoked_at = ? WHERE tenant_id = ? AND id = ? AND revoked_at = 0`, time.Now().UTC().Unix(), normTenant(tenantID), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
