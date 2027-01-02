package appkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// ErrInstanceLocked is returned (wrapped) by AcquireInstanceLock when another
// live process of this installation already holds the single-instance lock.
var ErrInstanceLocked = errors.New("another process of this installation is already running")

// InstanceLock is the single-instance lock of one installation. It is held
// until Release is called or the process exits. The operating system (file
// lock) or PostgreSQL (session advisory lock) releases it when the process
// dies, including after a crash or SIGKILL, so no stale lock is left behind.
type InstanceLock struct {
	release func() error
	desc    string
}

// String describes where the lock is held.
func (l *InstanceLock) String() string {
	if l == nil {
		return ""
	}
	return l.desc
}

// Release frees the lock. It is safe to call more than once.
func (l *InstanceLock) Release() error {
	if l == nil || l.release == nil {
		return nil
	}
	release := l.release
	l.release = nil
	return release()
}

// instanceLockFile is the lock file name inside the data directory.
const instanceLockFile = "instance.lock"

// lockHeldError describes a lock held by another process.
type lockHeldError struct {
	where  string
	holder string
}

func (e *lockHeldError) Error() string {
	msg := "single-instance lock " + e.where + " is held"
	if e.holder != "" {
		msg += " by " + e.holder
	}
	return msg + ": this installation runs exactly one process (see core ADR-0007); stop serve first"
}

func (e *lockHeldError) Unwrap() error { return ErrInstanceLocked }

func isPostgresDSN(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

// instancePostgresDSN returns the PostgreSQL DSN of the installation when any
// of its databases is PostgreSQL. The meta database is checked first, because
// every app has one.
func instancePostgresDSN(cfg Config) string {
	for _, dsn := range []string{cfg.metaDSN(), cfg.coreDSN(), cfg.authDSN()} {
		if isPostgresDSN(dsn) {
			return dsn
		}
	}
	return ""
}

// AcquireInstanceLock takes the single-instance lock of the installation
// described by cfg without waiting. For SQLite installations it takes an
// exclusive OS file lock on <data dir>/instance.lock. For PostgreSQL
// installations it takes pg_try_advisory_lock on a dedicated connection that
// stays open while the lock is held. It returns an error matching
// ErrInstanceLocked when another live process holds the lock.
func AcquireInstanceLock(ctx context.Context, cfg Config) (*InstanceLock, error) {
	if dsn := instancePostgresDSN(cfg); dsn != "" {
		return acquirePostgresLock(ctx, dsn, cfg.appName())
	}
	dir := cfg.dataDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("single-instance lock: %w", err)
	}
	return acquireFileLock(filepath.Join(dir, instanceLockFile))
}

// postgresLockKey derives the advisory lock key: the FNV-1a 64-bit hash of
// "fastygo/core/instance/<database>/<app>", read as a signed bigint.
// Advisory locks belong to the current database, and the app name keeps
// separate apps that share a database from blocking each other.
func postgresLockKey(database, app string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("fastygo/core/instance/" + database + "/" + app))
	return int64(h.Sum64())
}

func acquirePostgresLock(ctx context.Context, dsn, app string) (*InstanceLock, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("single-instance lock: %w", err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("single-instance lock: connect to PostgreSQL: %w", err)
	}
	fail := func(err error) (*InstanceLock, error) {
		_ = conn.Close()
		_ = db.Close()
		return nil, err
	}
	var database string
	if err := conn.QueryRowContext(ctx, "SELECT current_database()").Scan(&database); err != nil {
		return fail(fmt.Errorf("single-instance lock: %w", err))
	}
	_, _ = conn.ExecContext(ctx, "SELECT set_config('application_name', $1, false)", "fastygo-instance-lock:"+app)
	key := postgresLockKey(database, app)
	var ok bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&ok); err != nil {
		return fail(fmt.Errorf("single-instance lock: %w", err))
	}
	where := fmt.Sprintf("pg_advisory_lock(%d) for app %q in database %q", key, app, database)
	if !ok {
		holder := postgresLockHolder(ctx, conn, key)
		_, err := fail(&lockHeldError{where: where, holder: holder})
		return nil, err
	}
	return &InstanceLock{desc: "PostgreSQL " + where, release: func() error {
		_, err := conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key)
		return errors.Join(err, conn.Close(), db.Close())
	}}, nil
}

// postgresLockHolder finds the backend that holds the advisory lock for key.
// For the one-bigint form, classid/objid are the high/low 32 bits and objsubid is 1.
func postgresLockHolder(ctx context.Context, conn *sql.Conn, key int64) string {
	u := uint64(key)
	rows, err := conn.QueryContext(ctx, "SELECT a.pid, COALESCE(a.application_name, ''), COALESCE(host(a.client_addr), 'local')"+
		" FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid"+
		" WHERE l.locktype = 'advisory' AND l.granted AND l.objsubid = 1"+
		" AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())"+
		" AND l.classid = $1::oid AND l.objid = $2::oid", int64(u>>32), int64(u&0xffffffff))
	if err != nil {
		return ""
	}
	defer rows.Close()
	var holders []string
	for rows.Next() {
		var pid int
		var appName, addr string
		if err := rows.Scan(&pid, &appName, &addr); err != nil {
			return ""
		}
		holders = append(holders, fmt.Sprintf("PostgreSQL backend pid %d (%s, client %s)", pid, appName, addr))
	}
	return strings.Join(holders, ", ")
}

// serveTypeCommands are the long-running commands that own the installation's
// in-memory state and therefore take the single-instance lock.
var serveTypeCommands = map[string]bool{
	"serve":         true,
	"queue:work":    true,
	"schedule:work": true,
}

func commandTakesLock(name string) bool {
	if serveTypeCommands[name] {
		return true
	}
	if name == "migrate" || strings.HasPrefix(name, "migrate:") && name != "migrate:status" {
		return true
	}
	if name == "restore" || strings.HasSuffix(name, ":restore") || strings.HasSuffix(name, ":disaster-restore") || strings.Contains(name, "restore") {
		return true
	}
	if strings.HasSuffix(name, ":auth:reset-sessions") {
		return true
	}
	return false
}

// commandName mirrors Laravel Go's command line parsing: the command is the
// first argument that is not an option; leading global options are skipped,
// and no command means serve.
func commandName(args []string) string {
	global := map[string]bool{"q": true, "quiet": true, "v": true, "verbose": true, "vv": true, "vvv": true, "n": true, "no-interaction": true, "h": true, "help": true}
	for _, arg := range args {
		if arg == "-h" || arg == "-help" || arg == "--help" {
			return "help"
		}
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if !global[name] {
			break
		}
	}
	return "serve"
}

// instanceLockHeld keeps the lock, and its file or connection, reachable for
// the lifetime of the process.
var instanceLockHeld *InstanceLock

// lockForCommand takes the single-instance lock when args name a serve-type
// command. It does nothing in test binaries, which build applications in-process.
func lockForCommand(ctx context.Context, cfg Config, args []string) {
	if testing.Testing() || !commandTakesLock(commandName(args)) {
		return
	}
	lock, err := AcquireInstanceLock(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %s: %v\n", cfg.appName(), commandName(args), err)
		os.Exit(1)
	}
	instanceLockHeld = lock
}
