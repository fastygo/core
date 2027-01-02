package appkit_test

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The command-line tests build a real application binary, so the lock is
// exercised through appkit.Options exactly as adminity, cabinet, tasks and
// starter use it.
func buildLockApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "lockapp")
	cmd := exec.Command("go", "build", "-o", bin, "./internal/lockapp")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build lock app: %v\n%s", err, out)
	}
	return bin
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func appEnv(data, port string, extra ...string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ADMINITY_") || strings.HasPrefix(kv, "DATABASE_URL=") || strings.HasPrefix(kv, "SERVER_PORT=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ADMINITY_DATA="+data, "ADMINITY_ENV=dev", "SERVER_PORT="+port, "SERVER_HOST=127.0.0.1")
	return append(env, extra...)
}

func waitHTTP(port string) bool {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/admin/")
		if err == nil {
			resp.Body.Close()
			// The helper app has no embedded UI, so the panel answers 503; any
			// HTTP response means the server is up and holds the lock.
			if resp.StatusCode > 0 {
				return true
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func TestServeBinaryRefusesSecondProcessAndRecoversAfterKill(t *testing.T) {
	bin := buildLockApp(t)
	data := t.TempDir()
	port := freePort(t)
	pg := ""
	if os.Getenv("CORE_TEST_DB") == "postgres" {
		pg = os.Getenv("CORE_TEST_POSTGRES_DSN")
	}
	var extra []string
	if pg != "" {
		extra = append(extra, "ADMINITY_DSN="+pg)
	}

	start := func(port string) *exec.Cmd {
		cmd := exec.Command(bin, "serve")
		cmd.Env = appEnv(data, port, extra...)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}

	first := start(port)
	if !waitHTTP(port) {
		t.Fatal("first serve did not start")
	}

	second := exec.Command(bin, "serve")
	second.Env = appEnv(data, freePort(t), extra...)
	out, err := second.CombinedOutput()
	if err == nil {
		t.Fatalf("second serve started while the first was running:\n%s", out)
	}
	if !strings.Contains(string(out), "single-instance lock") || !strings.Contains(string(out), "already running") && !strings.Contains(string(out), "is held") {
		t.Fatalf("second serve failed without the lock message:\n%s", out)
	}
	t.Logf("second serve refused: %s", strings.TrimSpace(string(out)))

	// Short admin commands keep working while serve runs.
	mk := exec.Command(bin, "lockapp:make-user", "--email", "ops@example.test", "--password", "password-123", "--role", "admin")
	mk.Env = appEnv(data, freePort(t), extra...)
	if out, err := mk.CombinedOutput(); err != nil {
		t.Fatalf("make-user while serve runs: %v\n%s", err, out)
	}

	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.Wait()

	port2 := freePort(t)
	start(port2)
	if !waitHTTP(port2) {
		t.Fatal("serve did not start after the previous process was killed with kill -9")
	}
}
