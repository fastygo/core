package appkit_test

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastygo/core/appkit"
	_ "modernc.org/sqlite"
)

func TestAuthResetSessionsClearsSQLiteAndRefusesWhileServeRuns(t *testing.T) {
	bin := buildLockApp(t)
	data := t.TempDir()
	ctx := context.Background()
	dev := true
	demo := false
	cfg := appkit.Config{AppName: "lockapp", DataDir: data, Dev: &dev, Demo: &demo}
	if err := appkit.Install(ctx, cfg, false); err != nil {
		t.Fatalf("install: %v", err)
	}
	authPath := filepath.Join(data, "auth.db")
	db, err := sql.Open("sqlite", authPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sessions (id, payload, last_activity) VALUES ('sess-1', 'x', 1)"); err != nil {
		// Fall back if the sessions schema differs.
		if _, err2 := db.Exec("INSERT INTO sessions (id) VALUES ('sess-1')"); err2 != nil {
			t.Fatalf("insert session: %v / %v", err, err2)
		}
	}
	if _, err := db.Exec("UPDATE users SET remember_token = 'remember-before'"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	reset := exec.Command(bin, "lockapp:auth:reset-sessions")
	reset.Env = appEnv(data, freePort(t))
	if out, err := reset.CombinedOutput(); err != nil {
		t.Fatalf("reset-sessions: %v\n%s", err, out)
	}
	db, err = sql.Open("sqlite", authPath)
	if err != nil {
		t.Fatal(err)
	}
	var sessions int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("sessions = %d, want 0", sessions)
	}
	var token sql.NullString
	if err := db.QueryRow("SELECT remember_token FROM users LIMIT 1").Scan(&token); err != nil {
		t.Fatal(err)
	}
	if token.Valid {
		t.Fatalf("remember_token = %q, want NULL", token.String)
	}
	_ = db.Close()

	port := freePort(t)
	serve := exec.Command(bin, "serve")
	serve.Env = appEnv(data, port)
	serve.Stdout = os.Stderr
	serve.Stderr = os.Stderr
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serve.Process.Kill(); _ = serve.Wait() })
	if !waitHTTP(port) {
		t.Fatal("serve did not start")
	}
	blocked := exec.Command(bin, "lockapp:auth:reset-sessions")
	blocked.Env = appEnv(data, freePort(t))
	out, err := blocked.CombinedOutput()
	if err == nil {
		t.Fatalf("reset-sessions ran while serve was running:\n%s", out)
	}
	if !strings.Contains(string(out), "single-instance lock") {
		t.Fatalf("reset-sessions failed without the lock message:\n%s", out)
	}
}
