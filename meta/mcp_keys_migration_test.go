package meta

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestMCPKeyPrefixMigrationPreservesExistingKeys(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "panel.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutMCPKey(ctx, MCPKey{ID: "mcpk_old", Name: "old", UserID: "admin", Role: "admin", Digest: "digest", Scopes: []string{"records.read"}, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP INDEX mcp_keys_public_prefix", "ALTER TABLE mcp_keys DROP COLUMN public_prefix"} {
		if _, err := s.exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	k, err := s.FindMCPKeyByDigest(ctx, "digest")
	if err != nil || k.ID != "mcpk_old" || k.Prefix != "" {
		t.Fatalf("legacy key after migration: %+v %v", k, err)
	}
}
