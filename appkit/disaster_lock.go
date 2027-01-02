package appkit

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
)

// sqliteWriteLock holds a RESERVED SQLite lock so other connections, including
// those in another process, cannot commit writes. Readers and VACUUM INTO on a
// different connection still work. The lock lasts until the transaction ends.
type sqliteWriteLock struct {
	db   *sql.DB
	conn *sql.Conn
}

func lockSQLiteWrites(ctx context.Context, path string) (*sqliteWriteLock, error) {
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
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("lock %s for consistent backup: %w", filepath.Base(path), err)
	}
	return &sqliteWriteLock{db: db, conn: conn}, nil
}

func (l *sqliteWriteLock) close() {
	if l == nil {
		return
	}
	if l.conn != nil {
		_, _ = l.conn.ExecContext(context.Background(), "ROLLBACK")
	}
	if l.conn != nil {
		_ = l.conn.Close()
	}
	if l.db != nil {
		_ = l.db.Close()
	}
}
