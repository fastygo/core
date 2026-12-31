package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/auth"
	"go.laravel.com/hash"
	_ "modernc.org/sqlite"
)

func TestUsersAccountProvider(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := fgauth.EnsureSystemTables(ctx, db, fgauth.SQLite); err != nil {
		t.Fatal(err)
	}
	users := fgauth.NewUsers(db, fgauth.SQLite)
	u, err := users.CreateUser(ctx, "alice@example.com", "alice", "admin", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	ap := auth.NewUsersAccountProvider(users)

	if err := ap.ChangePassword(ctx, "alice", "wrong", "newpass123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong password = %v", err)
	}
	if err := ap.ChangePassword(ctx, "alice", "secret123", "newpass123"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	reloaded, _ := users.Find(ctx, u.ID)
	if !hash.Check("newpass123", reloaded.AuthPassword()) {
		t.Fatal("password not updated")
	}

	if err := ap.ChangeEmail(ctx, "alice", "wrong", "alice2@example.com"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong password for email = %v", err)
	}
	if err := ap.ChangeEmail(ctx, "alice", "newpass123", "alice2@example.com"); err != nil {
		t.Fatalf("ChangeEmail: %v", err)
	}
	reloaded, _ = users.Find(ctx, u.ID)
	if reloaded.Email != "alice2@example.com" {
		t.Fatalf("email = %q", reloaded.Email)
	}
}
