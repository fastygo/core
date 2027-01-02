package panel

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"sync"
	"time"
	"unsafe"

	"go.laravel.com/db"
	"go.laravel.com/session"
)

// sqlSessions adds cross-process atomicity to a Laravel Go database session
// store. Session rows carry a version used for compare-and-swap updates, and
// panel_session_lineage records session IDs that were destroyed or rotated so
// a replacement session cannot be created after the old ID was ended.
type sqlSessions struct {
	conn     *db.DB
	table    string
	lifetime time.Duration
	once     sync.Once
	initErr  error
}

type lineageRow struct {
	Successor sql.NullString
	UserID    sql.NullString
	Ended     int64
	Pending   int64
}

func unwrapStore(store session.Store) session.Store {
	for {
		v := reflect.ValueOf(store)
		if !v.IsValid() {
			return store
		}
		var e reflect.Value
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() {
				return store
			}
			e = v.Elem()
		case reflect.Struct:
			e = reflect.New(v.Type()).Elem()
			e.Set(v)
		default:
			return store
		}
		if e.Kind() != reflect.Struct {
			return store
		}
		var next session.Store
		for i := 0; i < e.NumField(); i++ {
			f := e.Field(i)
			if !f.CanAddr() {
				continue
			}
			val := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			if f.Kind() == reflect.Interface {
				if f.IsNil() {
					continue
				}
				if st, ok := val.Interface().(session.Store); ok {
					next = st
					break
				}
			}
			if f.Kind() == reflect.Pointer && !f.IsNil() {
				if st, ok := val.Interface().(session.Store); ok {
					next = st
					break
				}
			}
		}
		if next == nil {
			return store
		}
		store = next
	}
}

func sqlSessionsOf(store session.Store) *sqlSessions {
	store = unwrapStore(store)
	v := reflect.ValueOf(store)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Type().Name() != "DatabaseStore" {
		return nil
	}
	e := v.Elem()
	field := func(name string) reflect.Value {
		f := e.FieldByName(name)
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	}
	conn, _ := field("conn").Interface().(*db.DB)
	if conn == nil {
		return nil
	}
	return &sqlSessions{
		conn:     conn,
		table:    field("table").String(),
		lifetime: time.Duration(field("lifetime").Int()),
	}
}

func (s *sqlSessions) init(ctx context.Context) error {
	s.once.Do(func() {
		_, err := s.conn.Exec(ctx, "ALTER TABLE "+s.table+" ADD COLUMN version BIGINT NOT NULL DEFAULT 0")
		if err != nil && !duplicateColumn(err) {
			s.initErr = err
			return
		}
		if _, err := s.conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS panel_session_lineage (old_id TEXT PRIMARY KEY, successor TEXT NULL, user_id TEXT NULL, ended INTEGER NOT NULL DEFAULT 0, pending INTEGER NOT NULL DEFAULT 0, updated_at TIMESTAMP NOT NULL)"); err != nil {
			s.initErr = err
			return
		}
		if _, err := s.conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS panel_session_lock (id INTEGER PRIMARY KEY)"); err != nil {
			s.initErr = err
			return
		}
		_, s.initErr = s.conn.Exec(ctx, "INSERT INTO panel_session_lock (id) VALUES (1) ON CONFLICT (id) DO NOTHING")
	})
	return s.initErr
}

func duplicateColumn(err error) bool {
	msg := err.Error()
	for _, part := range []string{"duplicate column", "already exists"} {
		if containsFold(msg, part) {
			return true
		}
	}
	return false
}

func containsFold(s, sub string) bool {
	return len(s) >= len(sub) && (stringIndexFold(s, sub) >= 0)
}

func stringIndexFold(s, sub string) int {
	ls, lsub := len(s), len(sub)
	for i := 0; i+lsub <= ls; i++ {
		if equalFold(s[i:i+lsub], sub) {
			return i
		}
	}
	return -1
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func (s *sqlSessions) idleSince(ctx context.Context) time.Time {
	return time.Now().Add(-s.lifetime)
}

type sqlTx struct{ tx *db.DB }

func (s *sqlSessions) begin(ctx context.Context) (*sqlTx, error) {
	if err := s.init(ctx); err != nil {
		return nil, err
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// Serialize lineage and rotation transactions across processes. The update
	// takes a write lock on SQLite and a row lock on PostgreSQL until commit.
	if _, err := tx.Exec(ctx, "UPDATE panel_session_lock SET id = id WHERE id = 1"); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return &sqlTx{tx: tx}, nil
}

func (t *sqlTx) commit(ctx context.Context) error { return t.tx.Commit(ctx) }
func (t *sqlTx) rollback(ctx context.Context)     { _ = t.tx.Rollback(ctx) }

func (t *sqlTx) lineage(ctx context.Context, id string) (*lineageRow, error) {
	rows, err := t.tx.Select[lineageRow](ctx, "SELECT successor, user_id, ended, pending FROM panel_session_lineage WHERE old_id = ?", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (s *sqlSessions) lineage(ctx context.Context, id string) (*lineageRow, error) {
	if err := s.init(ctx); err != nil {
		return nil, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.rollback(ctx)
	row, err := tx.lineage(ctx, id)
	if err != nil {
		return nil, err
	}
	return row, tx.commit(ctx)
}

func (t *sqlTx) putLineage(ctx context.Context, id, successor, user string, ended, pending bool) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO panel_session_lineage (old_id, successor, user_id, ended, pending, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (old_id) DO UPDATE SET successor = excluded.successor, user_id = excluded.user_id, ended = excluded.ended, pending = excluded.pending, updated_at = excluded.updated_at",
		id, nullableString(successor), nullableString(user), boolInt(ended), boolInt(pending), time.Now())
	return err
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

var errSessionConflict = errors.New("session changed concurrently")
