package appkit_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/fastygo/core/appkit"
)

// TestOptionsStartsWhenDevAdminHasTwoFactor covers command startup such as
// make-user: appkit.Options opens the auth store and seeds the dev admin
// before the application scope exists. Once the dev admin has enabled
// two-factor authentication, loading that user must not need the encrypter
// from the application context.
func TestOptionsStartsWhenDevAdminHasTwoFactor(t *testing.T) {
	ctx := context.Background()
	dev := true
	demo := false
	dir := t.TempDir()
	cfg := appkit.Config{AppName: "starter", Brand: "Starter", DataDir: dir, Dev: &dev, Demo: &demo}
	if err := appkit.Install(ctx, cfg, false); err != nil {
		t.Fatalf("install: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec("UPDATE users SET two_factor = 'stored-two-factor-credentials' WHERE name = 'admin' OR email = 'admin@localhost'")
	if err != nil {
		t.Fatalf("mark dev admin two-factor: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("dev admin rows updated: %d", n)
	}
	_ = db.Close()

	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("building application options panicked: %v", p)
		}
	}()
	opts := appkit.Options(cfg)
	if len(opts.Commands) == 0 {
		t.Fatal("application options registered no commands")
	}
}
