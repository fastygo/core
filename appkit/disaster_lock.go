package appkit

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
)

// sqliteExclusiveLock holds an exclusive SQLite lock on one database file.
// The lock is held by this connection until it is closed, including across
// processes, so another process cannot commit writes while snapshots are taken.
type sqliteExclusiveLock struct {
	db   *sql.DB
	conn *sql.Conn
	path string
}

func lockSQLiteExclusive(ctx context.Context, path string) (*sqliteExclusiveLock, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s for snapshot lock: %w", filepath.Base(path), err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect %s for snapshot lock: %w", filepath.Base(path), err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 10000"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("busy timeout on %s: %w", filepath.Base(path), err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA locking_mode = EXCLUSIVE"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("exclusive locking mode on %s: %w", filepath.Base(path), err)
	}
	if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("lock %s for consistent backup: %w", filepath.Base(path), err)
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("hold lock on %s: %w", filepath.Base(path), err)
	}
	return &sqliteExclusiveLock{db: db, conn: conn, path: path}, nil
}

func (l *sqliteExclusiveLock) snapshot(ctx context.Context, dstPath string) error {
	escaped := strings.ReplaceAll(dstPath, "'", "''")
	if _, err := l.conn.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return fmt.Errorf("vacuum into %s: %w", filepath.Base(dstPath), err)
	}
	return sqliteIntegrityCheck(ctx, dstPath)
}

func (l *sqliteExclusiveLock) close() {
	if l == nil {
		return
	}
	if l.conn != nil {
		_ = l.conn.Close()
	}
	if l.db != nil {
		_ = l.db.Close()
	}
}
