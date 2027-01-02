package appkit

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestInstanceLockHelperProcess is not a real test: when started with
// APPKIT_LOCK_HELPER=1 it acts as a separate application process that takes
// the single-instance lock, reports the result, and waits until it is killed.
func TestInstanceLockHelperProcess(t *testing.T) {
	if os.Getenv("APPKIT_LOCK_HELPER") != "1" {
		t.Skip("helper process only")
	}
	cfg := Config{AppName: os.Getenv("APPKIT_LOCK_APP"), DataDir: os.Getenv("APPKIT_LOCK_DATA"), MetaDSN: os.Getenv("APPKIT_LOCK_META_DSN")}
	lock, err := AcquireInstanceLock(context.Background(), cfg)
	if err != nil {
		fmt.Println("refused:", err)
		os.Exit(3)
	}
	fmt.Println("locked:", lock)
	time.Sleep(5 * time.Minute)
	os.Exit(0)
}

type lockTarget struct {
	name string
	cfg  Config
}

func lockTargets(t *testing.T) []lockTarget {
	t.Helper()
	targets := []lockTarget{{name: "sqlite", cfg: Config{AppName: "locktest", DataDir: t.TempDir()}}}
	if pg := os.Getenv("CORE_TEST_POSTGRES_DSN"); pg != "" && os.Getenv("CORE_TEST_DB") == "postgres" {
		targets = append(targets, lockTarget{name: "postgres", cfg: Config{AppName: "locktest", DataDir: t.TempDir(), MetaDSN: pg}})
	}
	return targets
}

func startLockHelper(t *testing.T, target lockTarget) (*exec.Cmd, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInstanceLockHelperProcess$")
	cmd.Env = append(os.Environ(),
		"APPKIT_LOCK_HELPER=1",
		"APPKIT_LOCK_APP="+target.cfg.AppName,
		"APPKIT_LOCK_DATA="+target.cfg.DataDir,
		"APPKIT_LOCK_META_DSN="+target.cfg.MetaDSN,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			lines <- sc.Text()
			return
		}
		lines <- ""
	}()
	select {
	case line := <-lines:
		return cmd, line
	case <-time.After(60 * time.Second):
		t.Fatal("helper process did not report within 60s")
		return nil, ""
	}
}

func TestSecondProcessIsRefusedWhileFirstIsAlive(t *testing.T) {
	for _, target := range lockTargets(t) {
		t.Run(target.name, func(t *testing.T) {
			_, line := startLockHelper(t, target)
			if !strings.HasPrefix(line, "locked:") {
				t.Fatalf("first process did not take the lock: %q", line)
			}
			lock, err := AcquireInstanceLock(context.Background(), target.cfg)
			if err == nil {
				_ = lock.Release()
				t.Fatal("second start took the lock while the first process was alive")
			}
			if !errors.Is(err, ErrInstanceLocked) {
				t.Fatalf("second start failed with an unexpected error: %v", err)
			}
			if !strings.Contains(err.Error(), "single-instance lock") || !strings.Contains(err.Error(), "pid") {
				t.Fatalf("error does not name the lock and its holder: %v", err)
			}
			t.Logf("second start refused: %v", err)

			// A separate process is refused as well.
			_, line = startLockHelper(t, target)
			if !strings.HasPrefix(line, "refused:") || !strings.Contains(line, "single-instance lock") {
				t.Fatalf("second process was not refused: %q", line)
			}
		})
	}
}

func TestLockIsReleasedAfterKillMinusNine(t *testing.T) {
	for _, target := range lockTargets(t) {
		t.Run(target.name, func(t *testing.T) {
			cmd, line := startLockHelper(t, target)
			if !strings.HasPrefix(line, "locked:") {
				t.Fatalf("first process did not take the lock: %q", line)
			}
			if lock, err := AcquireInstanceLock(context.Background(), target.cfg); err == nil {
				_ = lock.Release()
				t.Fatal("lock was free while the first process was alive")
			}
			if err := cmd.Process.Kill(); err != nil { // SIGKILL on Unix
				t.Fatal(err)
			}
			_ = cmd.Wait()

			deadline := time.Now().Add(15 * time.Second)
			for {
				lock, err := AcquireInstanceLock(context.Background(), target.cfg)
				if err == nil {
					t.Logf("next start took %s", lock)
					if err := lock.Release(); err != nil {
						t.Fatal(err)
					}
					return
				}
				if !errors.Is(err, ErrInstanceLocked) || time.Now().After(deadline) {
					t.Fatalf("next start after kill -9 failed: %v", err)
				}
				time.Sleep(100 * time.Millisecond)
			}
		})
	}
}

func TestReleasedLockCanBeTakenAgain(t *testing.T) {
	for _, target := range lockTargets(t) {
		t.Run(target.name, func(t *testing.T) {
			first, err := AcquireInstanceLock(context.Background(), target.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := AcquireInstanceLock(context.Background(), target.cfg); !errors.Is(err, ErrInstanceLocked) {
				t.Fatalf("second acquire in the same process: %v", err)
			}
			if err := first.Release(); err != nil {
				t.Fatal(err)
			}
			if err := first.Release(); err != nil {
				t.Fatal(err)
			}
			second, err := AcquireInstanceLock(context.Background(), target.cfg)
			if err != nil {
				t.Fatalf("after release: %v", err)
			}
			_ = second.Release()
			if target.name == "sqlite" {
				if _, err := os.Stat(filepath.Join(target.cfg.DataDir, instanceLockFile)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDifferentAppsDoNotShareThePostgresLock(t *testing.T) {
	pg := os.Getenv("CORE_TEST_POSTGRES_DSN")
	if pg == "" || os.Getenv("CORE_TEST_DB") != "postgres" {
		t.Skip("PostgreSQL only")
	}
	a, err := AcquireInstanceLock(context.Background(), Config{AppName: "locktest-a", MetaDSN: pg})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	b, err := AcquireInstanceLock(context.Background(), Config{AppName: "locktest-b", MetaDSN: pg})
	if err != nil {
		t.Fatalf("another app on the same database was refused: %v", err)
	}
	_ = b.Release()
}

func TestCommandName(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "serve"},
		{[]string{"serve", "--port", "8080"}, "serve"},
		{[]string{"--port", "8080"}, "serve"},
		{[]string{"-v", "serve"}, "serve"},
		{[]string{"--no-interaction", "adminity:make-user"}, "adminity:make-user"},
		{[]string{"adminity:make-user", "--email", "a@b.c"}, "adminity:make-user"},
		{[]string{"queue:work"}, "queue:work"},
		{[]string{"--help"}, "help"},
		{[]string{"serve", "-h"}, "serve"},
	}
	for _, c := range cases {
		if got := commandName(c.args); got != c.want {
			t.Errorf("commandName(%q) = %q, want %q", c.args, got, c.want)
		}
	}
	for _, name := range []string{"serve", "queue:work", "schedule:work"} {
		if !serveTypeCommands[name] {
			t.Errorf("%s should take the lock", name)
		}
	}
	for _, name := range []string{"adminity:make-user", "adminity:install", "adminity:backup", "adminity:disaster-backup", "schedule:run", "list", "help", "migrate:status"} {
		if commandTakesLock(name) {
			t.Errorf("%s should not take the lock", name)
		}
	}
	for _, name := range []string{"serve", "queue:work", "schedule:work", "migrate", "migrate:fresh", "adminity:disaster-restore", "restore"} {
		if !commandTakesLock(name) {
			t.Errorf("%s should take the lock", name)
		}
	}
}
