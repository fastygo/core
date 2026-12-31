// Package meta is Core's own store for panel state that the core does not own:
// sessions, the trash (soft-deleted records kept for restore), roles, activity, panel logs and backups index.
package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/store/postgres"
	"github.com/fastygo/server/pkg/store/sqlstore"
	_ "github.com/jackc/pgx/v5/stdlib"

	_ "modernc.org/sqlite"
)

// DefaultTenant is the tenant ID used for single-tenant installations and migrated legacy data.
const DefaultTenant = "default"

func normTenant(id string) string {
	if id == "" {
		return DefaultTenant
	}
	return id
}

// Store persists panel state in SQLite or PostgreSQL.
type Store struct {
	db      *sql.DB
	dialect string // "sqlite" or "postgres"
	prefix  string // table prefix; "panel_" on PostgreSQL
}

// tx is a transaction whose queries go through the store's dialect.
type tx struct {
	*sql.Tx
	s *Store
}

var tableRef = regexp.MustCompile(`\b(ON|FROM|INTO|UPDATE|JOIN|TABLE(?:\s+IF\s+NOT\s+EXISTS)?)(\s+)(sessions|trash|roles|users|activity|logs|backups|views|uploads|notifications|profiles|record_history|erasure_tombstones|mcp_keys|user_dashboards|app_settings|session_security|confirmation_attempts|meta_migrations)\b`)

// rewrite maps a query written with SQLite syntax and unprefixed table names to the store dialect.
func (s *Store) rewrite(q string) string {
	if s.prefix != "" {
		q = tableRef.ReplaceAllString(q, "${1}${2}"+s.prefix+"${3}")
	}
	if s.dialect == "postgres" {
		// SQLite LIKE is case-insensitive for ASCII; PostgreSQL LIKE is not.
		q = strings.ReplaceAll(q, " LIKE ", " ILIKE ")
		q = sqlstore.Rebind(q, postgres.Dialect{})
	}
	return q
}

func (s *Store) exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return s.db.ExecContext(ctx, s.rewrite(q), args...)
}

func (s *Store) query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, s.rewrite(q), args...)
}

func (s *Store) queryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, s.rewrite(q), args...)
}

func (s *Store) beginTx(ctx context.Context) (*tx, error) {
	t, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &tx{Tx: t, s: s}, nil
}

func (t *tx) exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return t.Tx.ExecContext(ctx, t.s.rewrite(q), args...)
}

func (t *tx) query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return t.Tx.QueryContext(ctx, t.s.rewrite(q), args...)
}

// Dialect reports the database engine: "sqlite" or "postgres".
func (s *Store) Dialect() string { return s.dialect }

const schema = `
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  username TEXT NOT NULL,
  name TEXT NOT NULL,
  role TEXT NOT NULL,
  provider TEXT NOT NULL,
  impersonator TEXT NOT NULL DEFAULT '',
  tenant_id TEXT NOT NULL DEFAULT '',
  csrf TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS session_security (
  token_hash TEXT PRIMARY KEY,
  last_seen BIGINT NOT NULL,
  confirmed_until BIGINT NOT NULL DEFAULT 0,
  confirmed_owner TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS confirmation_attempts (
  username TEXT PRIMARY KEY,
  attempts BIGINT NOT NULL,
  window_start BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS trash (
  tenant_id TEXT NOT NULL DEFAULT 'default',
  dataset TEXT NOT NULL,
  collection TEXT NOT NULL,
  id TEXT NOT NULL,
  data TEXT NOT NULL,
  version INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  deleted_at INTEGER NOT NULL,
  deleted_by TEXT NOT NULL,
  PRIMARY KEY (dataset, collection, id)
);
CREATE TABLE IF NOT EXISTS roles (
  name TEXT PRIMARY KEY,
  label TEXT NOT NULL,
  grants TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS users (
  username TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  role TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS activity (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  at INTEGER NOT NULL,
  actor TEXT NOT NULL,
  dataset TEXT NOT NULL,
  collection TEXT NOT NULL,
  record_id TEXT NOT NULL,
  action TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  at INTEGER NOT NULL,
  level TEXT NOT NULL,
  message TEXT NOT NULL,
  attrs TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS logs_at ON logs (at);
CREATE TABLE IF NOT EXISTS backups (
  name TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  created_at INTEGER NOT NULL,
  size INTEGER NOT NULL,
  kind TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS views (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  user_id TEXT NOT NULL,
  resource TEXT NOT NULL,
  name TEXT NOT NULL,
  query TEXT NOT NULL,
  shared INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS uploads (
  tenant_id TEXT NOT NULL DEFAULT 'default',
  digest TEXT NOT NULL,
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  image INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL,
  uploaded_by TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (tenant_id, digest)
);
CREATE TABLE IF NOT EXISTS notifications (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  user_id TEXT NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL DEFAULT '',
  read_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS notifications_user ON notifications (user_id, created_at);
CREATE TABLE IF NOT EXISTS profiles (
  username TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  locale TEXT NOT NULL DEFAULT 'en',
  timezone TEXT NOT NULL DEFAULT 'UTC',
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS record_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  at INTEGER NOT NULL,
  actor TEXT NOT NULL,
  dataset TEXT NOT NULL,
  collection TEXT NOT NULL,
  record_id TEXT NOT NULL,
  action TEXT NOT NULL,
  before_data TEXT NOT NULL DEFAULT '',
  after_data TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS record_history_record ON record_history (tenant_id, dataset, collection, record_id, id);
CREATE TABLE IF NOT EXISTS erasure_tombstones (
  tenant_id TEXT NOT NULL DEFAULT 'default',
  dataset TEXT NOT NULL,
  collection TEXT NOT NULL DEFAULT '',
  record_id TEXT NOT NULL,
  erased_at INTEGER NOT NULL,
  PRIMARY KEY (tenant_id, dataset, collection, record_id)
);
CREATE INDEX IF NOT EXISTS erasure_tombstones_tenant ON erasure_tombstones (tenant_id, dataset, record_id);
CREATE TABLE IF NOT EXISTS mcp_keys (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  name TEXT NOT NULL,
  user_id TEXT NOT NULL,
  owner TEXT NOT NULL,
  role TEXT NOT NULL,
  digest TEXT NOT NULL UNIQUE,
  ending TEXT NOT NULL,
  scopes TEXT NOT NULL DEFAULT '["records.read"]',
  expires_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  revoked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  public_prefix TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS mcp_keys_tenant ON mcp_keys (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS mcp_keys_digest ON mcp_keys (digest);
CREATE TABLE IF NOT EXISTS user_dashboards (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL DEFAULT 'default',
  owner TEXT NOT NULL,
  title TEXT NOT NULL,
  shared INTEGER NOT NULL DEFAULT 0,
  widgets TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS user_dashboards_tenant ON user_dashboards (tenant_id, owner);
CREATE TABLE IF NOT EXISTS app_settings (
  tenant_id TEXT NOT NULL DEFAULT 'default',
  key TEXT NOT NULL,
  value TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (tenant_id, key)
);
`

// Open opens (or creates) the panel store at path. Use ":memory:" for tests.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, dialect: "sqlite"}
	if err := s.migrateMCPKeyPrefix(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// TablePrefix is prepended to panel tables stored in PostgreSQL, next to the core tables.
const TablePrefix = "panel_"

// OpenDSN opens the panel store selected by a DSN, following the same schemes as the core store:
// sqlite://path, file:..., :memory: or a bare path for SQLite; postgres:// or postgresql:// for PostgreSQL.
// PostgreSQL tables use the panel_ prefix.
func OpenDSN(ctx context.Context, dsn string) (*Store, error) {
	d := strings.TrimSpace(dsn)
	switch {
	case strings.HasPrefix(d, "postgres://"), strings.HasPrefix(d, "postgresql://"):
		return openPostgres(ctx, d)
	case strings.HasPrefix(d, "sqlite://"):
		return Open(ctx, strings.TrimPrefix(d, "sqlite://"))
	case strings.HasPrefix(d, "mariadb://"), strings.HasPrefix(d, "mysql://"), d == "", d == "memory://":
		return nil, fmt.Errorf("panel store: unsupported DSN %q; use sqlite:// or postgres://", dsn)
	default:
		return Open(ctx, d)
	}
}

func pgSchema() string {
	q := strings.ReplaceAll(schema, "INTEGER PRIMARY KEY AUTOINCREMENT", "BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY")
	q = tableRef.ReplaceAllString(q, "${1}${2}"+TablePrefix+"${3}")
	return q
}

// LegacyTablePrefix is the table prefix Adminity used for panel tables in PostgreSQL before the
// extraction. When such tables exist and no panel_ tables do, they are renamed to panel_.
const LegacyTablePrefix = "adminity_panel_"

func renameLegacyPrefix(ctx context.Context, db *sql.DB) error {
	var legacy, current bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass(current_schema() || '.' || $1) IS NOT NULL, to_regclass(current_schema() || '.' || $2) IS NOT NULL`,
		LegacyTablePrefix+"sessions", TablePrefix+"sessions").Scan(&legacy, &current); err != nil {
		return fmt.Errorf("panel store: %w", err)
	}
	if !legacy || current {
		return nil
	}
	for _, t := range append([]string{}, legacyTables...) {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass(current_schema() || '.' || $1) IS NOT NULL`, LegacyTablePrefix+t).Scan(&exists); err != nil {
			return fmt.Errorf("panel store: %w", err)
		}
		if !exists {
			continue
		}
		if _, err := db.ExecContext(ctx, `ALTER TABLE `+LegacyTablePrefix+t+` RENAME TO `+TablePrefix+t); err != nil {
			return fmt.Errorf("panel store: rename %s%s: %w", LegacyTablePrefix, t, err)
		}
	}
	return nil
}

var legacyTables = []string{"sessions", "trash", "roles", "users", "activity", "logs", "backups", "views", "uploads", "notifications", "profiles", "meta_migrations"}

func openPostgres(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	sqlstore.ApplyPoolConfig(db, sqlstore.DefaultPoolConfig())
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("panel store: %w", err)
	}
	s := &Store{db: db, dialect: "postgres", prefix: TablePrefix}
	if err := renameLegacyPrefix(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, pgSchema()); err != nil {
		db.Close()
		return nil, fmt.Errorf("panel store schema: %w", err)
	}
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS notifications_tenant_user ON notifications (tenant_id, user_id, created_at)",
		"CREATE INDEX IF NOT EXISTS logs_tenant_at ON logs (tenant_id, at)",
		"CREATE INDEX IF NOT EXISTS activity_tenant_at ON activity (tenant_id, at)",
		"CREATE INDEX IF NOT EXISTS trash_tenant ON trash (tenant_id, dataset, collection)",
		"CREATE TABLE IF NOT EXISTS meta_migrations (name TEXT PRIMARY KEY, applied_at BIGINT NOT NULL)",
	}
	for _, q := range indexes {
		if _, err := s.exec(ctx, q); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := s.migrateMCPKeyPrefix(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func hasColumn(ctx context.Context, db *sql.DB, table, col string) (bool, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

// migrate upgrades existing pre-tenancy SQLite databases in place, preserving all rows
// under the default tenant.
func migrate(ctx context.Context, db *sql.DB) error {
	addTenant := []struct {
		table string
		dflt  string
	}{
		{"sessions", ""},
		{"trash", DefaultTenant},
		{"activity", DefaultTenant},
		{"logs", DefaultTenant},
		{"backups", DefaultTenant},
		{"views", DefaultTenant},
		{"notifications", DefaultTenant},
	}
	for _, item := range addTenant {
		ok, err := hasColumn(ctx, db, item.table, "tenant_id")
		if err != nil {
			return err
		}
		if !ok {
			q := fmt.Sprintf("ALTER TABLE %s ADD COLUMN tenant_id TEXT NOT NULL DEFAULT '%s'", item.table, item.dflt)
			if _, err := db.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("migrate %s: %w", item.table, err)
			}
		}
	}
	ok, err := hasColumn(ctx, db, "uploads", "tenant_id")
	if err != nil {
		return err
	}
	if !ok {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		steps := []string{
			"ALTER TABLE uploads RENAME TO uploads_legacy",
			`CREATE TABLE uploads (
			  tenant_id TEXT NOT NULL DEFAULT 'default',
			  digest TEXT NOT NULL,
			  name TEXT NOT NULL,
			  mime TEXT NOT NULL,
			  image INTEGER NOT NULL DEFAULT 0,
			  size INTEGER NOT NULL,
			  uploaded_by TEXT NOT NULL,
			  created_at INTEGER NOT NULL,
			  PRIMARY KEY (tenant_id, digest)
			)`,
			`INSERT INTO uploads (tenant_id, digest, name, mime, image, size, uploaded_by, created_at)
			  SELECT 'default', digest, name, mime, image, size, uploaded_by, created_at FROM uploads_legacy`,
			"DROP TABLE uploads_legacy",
		}
		for _, q := range steps {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migrate uploads: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS notifications_tenant_user ON notifications (tenant_id, user_id, created_at)",
		"CREATE INDEX IF NOT EXISTS logs_tenant_at ON logs (tenant_id, at)",
		"CREATE INDEX IF NOT EXISTS activity_tenant_at ON activity (tenant_id, at)",
		"CREATE INDEX IF NOT EXISTS trash_tenant ON trash (tenant_id, dataset, collection)",
	}
	for _, q := range indexes {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Session is a signed-in panel session.
type Session struct {
	TokenHash    string
	UserID       string
	Username     string
	Name         string
	Role         string
	Provider     string
	Impersonator string
	TenantID     string
	CSRF         string
	ExpiresAt    time.Time
}

// PutSession stores a session.
func (s *Store) PutSession(ctx context.Context, x Session) error {
	if err := s.clearChangedConfirmation(ctx, x); err != nil {
		return err
	}
	_, err := s.exec(ctx, `INSERT INTO sessions
	  (token_hash, user_id, username, name, role, provider, impersonator, tenant_id, csrf, created_at, expires_at)
	  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (token_hash) DO UPDATE SET user_id = excluded.user_id, username = excluded.username, name = excluded.name, role = excluded.role, provider = excluded.provider, impersonator = excluded.impersonator, tenant_id = excluded.tenant_id, csrf = excluded.csrf, created_at = excluded.created_at, expires_at = excluded.expires_at`,
		x.TokenHash, x.UserID, x.Username, x.Name, x.Role, x.Provider, x.Impersonator, x.TenantID, x.CSRF, time.Now().Unix(), x.ExpiresAt.Unix())
	return err
}

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Session loads a session that has not expired.
func (s *Store) Session(ctx context.Context, hash string) (Session, error) {
	var x Session
	var exp int64
	err := s.queryRow(ctx, `SELECT token_hash, user_id, username, name, role, provider, impersonator, tenant_id, csrf, expires_at
	  FROM sessions WHERE token_hash = ?`, hash).
		Scan(&x.TokenHash, &x.UserID, &x.Username, &x.Name, &x.Role, &x.Provider, &x.Impersonator, &x.TenantID, &x.CSRF, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	x.ExpiresAt = time.Unix(exp, 0)
	if err == nil && time.Now().After(x.ExpiresAt) {
		_ = s.DeleteSession(ctx, hash)
		return Session{}, ErrNotFound
	}
	return x, err
}

// DeleteSession removes a session.
func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.exec(ctx, "DELETE FROM sessions WHERE token_hash = ?", hash)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "DELETE FROM session_security WHERE token_hash = ?", hash)
	return err
}

// TrashItem is a soft-deleted record.
type TrashItem struct {
	TenantID   string         `json:"-"`
	Dataset    string         `json:"dataset"`
	Collection string         `json:"collection"`
	ID         string         `json:"id"`
	Data       map[string]any `json:"data"`
	Version    int64          `json:"version"`
	CreatedAt  string         `json:"createdAt"`
	DeletedAt  time.Time      `json:"deletedAt"`
	DeletedBy  string         `json:"deletedBy"`
}

// StageTrash saves a trash copy before the core deletion and returns the entry it replaced, if any.
// The trash key spans tenants, so the previous entry is read regardless of tenant.
func (s *Store) StageTrash(ctx context.Context, t TrashItem) (*TrashItem, error) {
	data, err := json.Marshal(t.Data)
	if err != nil {
		return nil, err
	}
	ptx, err := s.beginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer ptx.Rollback()
	var previous *TrashItem
	rows, err := ptx.query(ctx, `SELECT tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by
	  FROM trash WHERE dataset = ? AND collection = ? AND id = ?`, t.Dataset, t.Collection, t.ID)
	if err != nil {
		return nil, err
	}
	if rows.Next() {
		prev, err := scanTrash(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		previous = &prev
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	_, err = ptx.exec(ctx, `INSERT INTO trash
	  (tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (dataset, collection, id) DO UPDATE SET tenant_id = excluded.tenant_id, data = excluded.data, version = excluded.version, created_at = excluded.created_at, deleted_at = excluded.deleted_at, deleted_by = excluded.deleted_by`,
		normTenant(t.TenantID), t.Dataset, t.Collection, t.ID, string(data), t.Version, t.CreatedAt, t.DeletedAt.Unix(), t.DeletedBy)
	if err != nil {
		return nil, err
	}
	if err := ptx.Commit(); err != nil {
		return nil, err
	}
	return previous, nil
}

// PutTrash keeps a deleted record for restore.
func (s *Store) PutTrash(ctx context.Context, t TrashItem) error {
	data, err := json.Marshal(t.Data)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `INSERT INTO trash
	  (tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (dataset, collection, id) DO UPDATE SET tenant_id = excluded.tenant_id, data = excluded.data, version = excluded.version, created_at = excluded.created_at, deleted_at = excluded.deleted_at, deleted_by = excluded.deleted_by`,
		normTenant(t.TenantID), t.Dataset, t.Collection, t.ID, string(data), t.Version, t.CreatedAt, t.DeletedAt.Unix(), t.DeletedBy)
	return err
}

func scanTrash(rows *sql.Rows) (TrashItem, error) {
	var t TrashItem
	var data string
	var at int64
	err := rows.Scan(&t.TenantID, &t.Dataset, &t.Collection, &t.ID, &data, &t.Version, &t.CreatedAt, &at, &t.DeletedBy)
	t.DeletedAt = time.Unix(at, 0).UTC()
	if err == nil {
		err = json.Unmarshal([]byte(data), &t.Data)
	}
	return t, err
}

// Trash lists deleted records of a collection in a tenant, newest first.
func (s *Store) Trash(ctx context.Context, tenantID, dataset, collection string) ([]TrashItem, error) {
	rows, err := s.query(ctx, `SELECT tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by
	  FROM trash WHERE tenant_id = ? AND dataset = ? AND collection = ? ORDER BY deleted_at DESC, id`, normTenant(tenantID), dataset, collection)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrashItem{}
	for rows.Next() {
		t, err := scanTrash(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TrashItem loads one deleted record in a tenant.
func (s *Store) TrashItem(ctx context.Context, tenantID, dataset, collection, id string) (TrashItem, error) {
	rows, err := s.query(ctx, `SELECT tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by
	  FROM trash WHERE tenant_id = ? AND dataset = ? AND collection = ? AND id = ?`, normTenant(tenantID), dataset, collection, id)
	if err != nil {
		return TrashItem{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return TrashItem{}, ErrNotFound
	}
	return scanTrash(rows)
}

// DropTrash removes a deleted record from a tenant's trash.
func (s *Store) DropTrash(ctx context.Context, tenantID, dataset, collection, id string) error {
	res, err := s.exec(ctx, "DELETE FROM trash WHERE tenant_id = ? AND dataset = ? AND collection = ? AND id = ?", normTenant(tenantID), dataset, collection, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TrashCounts counts deleted records per "dataset/collection" in a tenant.
func (s *Store) TrashCounts(ctx context.Context, tenantID string) (map[string]int, error) {
	rows, err := s.query(ctx, "SELECT dataset, collection, COUNT(*) FROM trash WHERE tenant_id = ? GROUP BY dataset, collection", normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var d, c string
		var n int
		if err := rows.Scan(&d, &c, &n); err != nil {
			return nil, err
		}
		out[d+"/"+c] = n
	}
	return out, rows.Err()
}

// Role is a named set of grants: resource key ("dataset/collection" or "*") to operations.
type Role struct {
	Name   string              `json:"name"`
	Label  string              `json:"label"`
	Grants map[string][]string `json:"grants"`
}

// Roles lists roles by name.
func (s *Store) Roles(ctx context.Context) ([]Role, error) {
	rows, err := s.query(ctx, "SELECT name, label, grants FROM roles ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var r Role
		var g string
		if err := rows.Scan(&r.Name, &r.Label, &g); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(g), &r.Grants); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutRole creates or replaces a role.
func (s *Store) PutRole(ctx context.Context, r Role) error {
	if r.Grants == nil {
		r.Grants = map[string][]string{}
	}
	g, err := json.Marshal(r.Grants)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "INSERT INTO roles (name, label, grants) VALUES (?, ?, ?) ON CONFLICT (name) DO UPDATE SET label = excluded.label, grants = excluded.grants", r.Name, r.Label, string(g))
	return err
}

// DeleteRole removes a role.
func (s *Store) DeleteRole(ctx context.Context, name string) error {
	_, err := s.exec(ctx, "DELETE FROM roles WHERE name = ?", name)
	return err
}

// SplitRoles parses a single or comma-separated role string into unique non-empty role names.
func SplitRoles(role string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(role, ",") {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// JoinRoles normalizes and joins one or more role names for storage.
func JoinRoles(roles []string) string {
	var out []string
	seen := map[string]bool{}
	for _, r := range roles {
		for _, name := range SplitRoles(r) {
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return strings.Join(out, ",")
}

// UserRole returns the role assigned to a username, if any.
func (s *Store) UserRole(ctx context.Context, username string) (string, error) {
	var role string
	err := s.queryRow(ctx, "SELECT role FROM users WHERE username = ?", username).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

// PutUser assigns a role to a username.
// UpdateUserName updates a user's display name without modifying their role.
func (s *Store) UpdateUserName(ctx context.Context, username, name string) error {
	_, err := s.exec(ctx, `UPDATE users SET name = ? WHERE username = ?`, name, username)
	return err
}

func (s *Store) PutUser(ctx context.Context, username, name, role string) error {
	_, err := s.exec(ctx, "INSERT INTO users (username, name, role) VALUES (?, ?, ?) ON CONFLICT (username) DO UPDATE SET name = excluded.name, role = excluded.role", username, name, role)
	return err
}

// Users lists assigned users.
func (s *Store) Users(ctx context.Context) ([]map[string]string, error) {
	rows, err := s.query(ctx, "SELECT username, name, role FROM users ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]string{}
	for rows.Next() {
		var u, n, r string
		if err := rows.Scan(&u, &n, &r); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{"username": u, "name": n, "role": r})
	}
	return out, rows.Err()
}

// Activity is one audit entry.
type Activity struct {
	TenantID   string    `json:"-"`
	At         time.Time `json:"at"`
	Actor      string    `json:"actor"`
	Dataset    string    `json:"dataset"`
	Collection string    `json:"collection"`
	RecordID   string    `json:"recordId"`
	Action     string    `json:"action"`
}

// LogActivity appends an audit entry.
func (s *Store) LogActivity(ctx context.Context, a Activity) error {
	_, err := s.exec(ctx, `INSERT INTO activity (tenant_id, at, actor, dataset, collection, record_id, action) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		normTenant(a.TenantID), a.At.Unix(), a.Actor, a.Dataset, a.Collection, a.RecordID, a.Action)
	return err
}

// RecentActivity lists the newest audit entries in a tenant.
func (s *Store) RecentActivity(ctx context.Context, tenantID string, limit int) ([]Activity, error) {
	rows, err := s.query(ctx, "SELECT at, actor, dataset, collection, record_id, action FROM activity WHERE tenant_id = ? ORDER BY id DESC LIMIT ?", normTenant(tenantID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		var at int64
		if err := rows.Scan(&at, &a.Actor, &a.Dataset, &a.Collection, &a.RecordID, &a.Action); err != nil {
			return nil, err
		}
		a.TenantID = normTenant(tenantID)
		a.At = time.Unix(at, 0).UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// LogEntry is one panel log line.
type LogEntry struct {
	ID      int64          `json:"id"`
	At      time.Time      `json:"at"`
	Level   string         `json:"level"`
	Message string         `json:"message"`
	Attrs   map[string]any `json:"attrs"`
}

// WriteLog stores a warning or error for the log viewer in a tenant.
func (s *Store) WriteLog(ctx context.Context, tenantID, level, message string, attrs map[string]any) error {
	if attrs == nil {
		attrs = map[string]any{}
	}
	a, _ := json.Marshal(attrs)
	_, err := s.exec(ctx, "INSERT INTO logs (tenant_id, at, level, message, attrs) VALUES (?, ?, ?, ?, ?)", normTenant(tenantID), time.Now().Unix(), level, message, string(a))
	return err
}

// Logs lists log entries in a tenant, newest first, optionally filtered by level and a search term.
func (s *Store) Logs(ctx context.Context, tenantID, level, q string, limit int) ([]LogEntry, error) {
	rows, err := s.query(ctx, `SELECT id, at, level, message, attrs FROM logs
	  WHERE tenant_id = ? AND (? = '' OR level = ?) AND (? = '' OR message LIKE '%' || ? || '%') ORDER BY id DESC LIMIT ?`, normTenant(tenantID), level, level, q, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var e LogEntry
		var at int64
		var attrs string
		if err := rows.Scan(&e.ID, &at, &e.Level, &e.Message, &attrs); err != nil {
			return nil, err
		}
		e.At = time.Unix(at, 0).UTC()
		_ = json.Unmarshal([]byte(attrs), &e.Attrs)
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneLogs deletes log entries older than age.
func (s *Store) PruneLogs(ctx context.Context, age time.Duration) error {
	_, err := s.exec(ctx, "DELETE FROM logs WHERE at < ?", time.Now().Add(-age).Unix())
	return err
}

// Backup is one stored backup file.
type Backup struct {
	TenantID  string    `json:"-"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	Kind      string    `json:"kind"`
}

// PutBackup records a backup.
func (s *Store) PutBackup(ctx context.Context, b Backup) error {
	_, err := s.exec(ctx, "INSERT INTO backups (name, tenant_id, created_at, size, kind) VALUES (?, ?, ?, ?, ?) ON CONFLICT (name) DO UPDATE SET tenant_id = excluded.tenant_id, created_at = excluded.created_at, size = excluded.size, kind = excluded.kind", b.Name, normTenant(b.TenantID), b.CreatedAt.Unix(), b.Size, b.Kind)
	return err
}

// Backups lists backups for a tenant, newest first.
func (s *Store) Backups(ctx context.Context, tenantID string) ([]Backup, error) {
	rows, err := s.query(ctx, "SELECT name, created_at, size, kind FROM backups WHERE tenant_id = ? ORDER BY created_at DESC, name DESC", normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Backup{}
	for rows.Next() {
		var b Backup
		var at int64
		if err := rows.Scan(&b.Name, &at, &b.Size, &b.Kind); err != nil {
			return nil, err
		}
		b.TenantID = normTenant(tenantID)
		b.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, b)
	}
	return out, rows.Err()
}

// HasBackup reports whether a backup belongs to a tenant.
func (s *Store) HasBackup(ctx context.Context, tenantID, name string) (bool, error) {
	var n int
	err := s.queryRow(ctx, "SELECT COUNT(*) FROM backups WHERE tenant_id = ? AND name = ?", normTenant(tenantID), name).Scan(&n)
	return n > 0, err
}

// DeleteBackup forgets a backup belonging to a tenant.
func (s *Store) DeleteBackup(ctx context.Context, tenantID, name string) error {
	res, err := s.exec(ctx, "DELETE FROM backups WHERE tenant_id = ? AND name = ?", normTenant(tenantID), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("panel store: %w", err)
	}
	return nil
}

// SavedView is a named filter/sort/search view for a resource.
type SavedView struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"-"`
	UserID    string    `json:"userId"`
	Resource  string    `json:"resource"`
	Name      string    `json:"name"`
	Query     string    `json:"query"`
	Shared    bool      `json:"shared"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) PutView(ctx context.Context, v SavedView) error {
	sh := 0
	if v.Shared {
		sh = 1
	}
	_, err := s.exec(ctx, `INSERT INTO views (id, tenant_id, user_id, resource, name, query, shared, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET tenant_id = excluded.tenant_id, user_id = excluded.user_id, resource = excluded.resource, name = excluded.name, query = excluded.query, shared = excluded.shared, created_at = excluded.created_at`,
		v.ID, normTenant(v.TenantID), v.UserID, v.Resource, v.Name, v.Query, sh, time.Now().Unix())
	return err
}

func (s *Store) ListViews(ctx context.Context, tenantID, userID, resource string) ([]SavedView, error) {
	rows, err := s.query(ctx, `SELECT id, user_id, resource, name, query, shared, created_at FROM views WHERE tenant_id = ? AND resource = ? AND (user_id = ? OR shared = 1) ORDER BY created_at DESC`, normTenant(tenantID), resource, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedView
	for rows.Next() {
		var v SavedView
		var sh int
		var at int64
		if err := rows.Scan(&v.ID, &v.UserID, &v.Resource, &v.Name, &v.Query, &sh, &at); err != nil {
			return nil, err
		}
		v.TenantID = normTenant(tenantID)
		v.Shared = sh == 1
		v.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) DeleteView(ctx context.Context, tenantID, id, userID string) error {
	res, err := s.exec(ctx, `DELETE FROM views WHERE tenant_id = ? AND id = ? AND user_id = ?`, normTenant(tenantID), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UploadMeta tracks uploaded media files.
type UploadMeta struct {
	TenantID   string    `json:"-"`
	Digest     string    `json:"digest"`
	Name       string    `json:"name"`
	MIME       string    `json:"mime"`
	Image      bool      `json:"image"`
	Size       int       `json:"size"`
	UploadedBy string    `json:"uploadedBy"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (s *Store) PutUploadMeta(ctx context.Context, u UploadMeta) error {
	img := 0
	if u.Image {
		img = 1
	}
	_, err := s.exec(ctx, `INSERT INTO uploads (tenant_id, digest, name, mime, image, size, uploaded_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, digest) DO UPDATE SET name = excluded.name, mime = excluded.mime, image = excluded.image, size = excluded.size, uploaded_by = excluded.uploaded_by, created_at = excluded.created_at`,
		normTenant(u.TenantID), u.Digest, u.Name, u.MIME, img, u.Size, u.UploadedBy, time.Now().Unix())
	return err
}

func (s *Store) ListUploads(ctx context.Context, tenantID string) ([]UploadMeta, error) {
	rows, err := s.query(ctx, `SELECT digest, name, mime, image, size, uploaded_by, created_at FROM uploads WHERE tenant_id = ? ORDER BY created_at DESC LIMIT 200`, normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UploadMeta
	for rows.Next() {
		var u UploadMeta
		var img int
		var at int64
		if err := rows.Scan(&u.Digest, &u.Name, &u.MIME, &img, &u.Size, &u.UploadedBy, &at); err != nil {
			return nil, err
		}
		u.TenantID = normTenant(tenantID)
		u.Image = img == 1
		u.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// AllUploads returns every legacy upload row of every tenant, without the list limit.
// Starters use it to migrate file-based uploads into the media store.
func (s *Store) AllUploads(ctx context.Context) ([]UploadMeta, error) {
	rows, err := s.query(ctx, `SELECT tenant_id, digest, name, mime, image, size, uploaded_by, created_at FROM uploads ORDER BY tenant_id, created_at, digest`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UploadMeta
	for rows.Next() {
		var u UploadMeta
		var img int
		var at int64
		if err := rows.Scan(&u.TenantID, &u.Digest, &u.Name, &u.MIME, &img, &u.Size, &u.UploadedBy, &at); err != nil {
			return nil, err
		}
		u.Image = img == 1
		u.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// HasUpload reports whether a tenant owns an upload with this digest.
func (s *Store) HasUpload(ctx context.Context, tenantID, digest string) (bool, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM uploads WHERE tenant_id = ? AND digest = ?`, normTenant(tenantID), digest).Scan(&n)
	return n > 0, err
}

// UploadRefCount reports how many tenants still reference a content-addressed digest.
func (s *Store) UploadRefCount(ctx context.Context, digest string) (int, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM uploads WHERE digest = ?`, digest).Scan(&n)
	return n, err
}

func (s *Store) DeleteUploadMeta(ctx context.Context, tenantID, digest string) error {
	res, err := s.exec(ctx, `DELETE FROM uploads WHERE tenant_id = ? AND digest = ?`, normTenant(tenantID), digest)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Notification is an in-panel user notification.
type Notification struct {
	ID        int64     `json:"id"`
	TenantID  string    `json:"-"`
	UserID    string    `json:"userId"`
	Title     string    `json:"title"`
	Body      string    `json:"body,omitempty"`
	URL       string    `json:"url,omitempty"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) AddNotification(ctx context.Context, tenantID, userID, title, body, url string) error {
	_, err := s.exec(ctx, `INSERT INTO notifications (tenant_id, user_id, title, body, url, read_at, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)`,
		normTenant(tenantID), userID, title, body, url, time.Now().Unix())
	return err
}

func (s *Store) ListNotifications(ctx context.Context, tenantID, userID string, limit int) ([]Notification, int, error) {
	if limit <= 0 {
		limit = 30
	}
	tid := normTenant(tenantID)
	rows, err := s.query(ctx, `SELECT id, user_id, title, body, url, read_at, created_at FROM notifications WHERE tenant_id = ? AND (user_id = ? OR user_id = '*') ORDER BY id DESC LIMIT ?`, tid, userID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		var readAt, at int64
		if err := rows.Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.URL, &readAt, &at); err != nil {
			return nil, 0, err
		}
		n.TenantID = tid
		n.Read = readAt > 0
		n.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, err
	}
	rows.Close()
	// Count all unread notifications in this tenant, including those beyond the returned list.
	var unread int
	if err := s.queryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE tenant_id = ? AND (user_id = ? OR user_id = '*') AND read_at = 0`, tid, userID).Scan(&unread); err != nil {
		return nil, 0, err
	}
	return out, unread, nil
}

func (s *Store) MarkNotificationRead(ctx context.Context, tenantID string, id int64, userID string) error {
	res, err := s.exec(ctx, `UPDATE notifications SET read_at = ? WHERE tenant_id = ? AND id = ? AND (user_id = ? OR user_id = '*')`, time.Now().Unix(), normTenant(tenantID), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MarkAllNotificationsRead(ctx context.Context, tenantID, userID string) error {
	_, err := s.exec(ctx, `UPDATE notifications SET read_at = ? WHERE tenant_id = ? AND read_at = 0 AND (user_id = ? OR user_id = '*')`, time.Now().Unix(), normTenant(tenantID), userID)
	return err
}

// Profile holds user profile settings.
type Profile struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Locale      string `json:"locale"`
	Timezone    string `json:"timezone"`
}

func (s *Store) GetProfile(ctx context.Context, username string) (Profile, error) {
	var p Profile
	err := s.queryRow(ctx, `SELECT username, display_name, email, locale, timezone FROM profiles WHERE username = ?`, username).
		Scan(&p.Username, &p.DisplayName, &p.Email, &p.Locale, &p.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	return p, err
}

func (s *Store) PutProfile(ctx context.Context, p Profile) error {
	_, err := s.exec(ctx, `INSERT INTO profiles (username, display_name, email, locale, timezone, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (username) DO UPDATE SET display_name = excluded.display_name, email = excluded.email, locale = excluded.locale, timezone = excluded.timezone, updated_at = excluded.updated_at`,
		p.Username, p.DisplayName, p.Email, p.Locale, p.Timezone, time.Now().Unix())
	return err
}

// panelTables lists panel tables and their columns in a stable order, used to copy panel.db into PostgreSQL.
var panelTables = []struct {
	name string
	cols string
}{
	{"sessions", "token_hash, user_id, username, name, role, provider, impersonator, tenant_id, csrf, created_at, expires_at"},
	{"trash", "tenant_id, dataset, collection, id, data, version, created_at, deleted_at, deleted_by"},
	{"roles", "name, label, grants"},
	{"users", "username, name, role"},
	{"activity", "id, tenant_id, at, actor, dataset, collection, record_id, action"},
	{"logs", "id, tenant_id, at, level, message, attrs"},
	{"backups", "name, tenant_id, created_at, size, kind"},
	{"views", "id, tenant_id, user_id, resource, name, query, shared, created_at"},
	{"uploads", "tenant_id, digest, name, mime, image, size, uploaded_by, created_at"},
	{"notifications", "id, tenant_id, user_id, title, body, url, read_at, created_at"},
	{"profiles", "username, display_name, email, locale, timezone, updated_at"},
}

const legacyImport = "import-panel-db"

// ImportSQLite copies an existing SQLite panel.db into an empty PostgreSQL panel store, once.
// The SQLite file is opened first so that legacy databases gain their tenant columns, and it is left unchanged afterwards.
// It reports whether rows were copied. A PostgreSQL store that already holds panel data is left alone and marked as done.
func (s *Store) ImportSQLite(ctx context.Context, path string) (bool, error) {
	if s.dialect != "postgres" {
		return false, nil
	}
	var done int
	if err := s.queryRow(ctx, "SELECT COUNT(*) FROM meta_migrations WHERE name = ?", legacyImport).Scan(&done); err != nil {
		return false, err
	}
	if done > 0 {
		return false, nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	mark := func(tx *tx) error {
		_, err := tx.exec(ctx, "INSERT INTO meta_migrations (name, applied_at) VALUES (?, ?) ON CONFLICT (name) DO NOTHING", legacyImport, time.Now().Unix())
		return err
	}
	for _, tb := range panelTables {
		var n int
		if err := s.queryRow(ctx, "SELECT COUNT(*) FROM "+tb.name).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			tx, err := s.beginTx(ctx)
			if err != nil {
				return false, err
			}
			defer tx.Rollback()
			if err := mark(tx); err != nil {
				return false, err
			}
			return false, tx.Commit()
		}
	}
	src, err := Open(ctx, path)
	if err != nil {
		return false, fmt.Errorf("open %s: %w", path, err)
	}
	defer src.Close()

	tx, err := s.beginTx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	copied := false
	for _, tb := range panelTables {
		rows, err := src.db.QueryContext(ctx, "SELECT "+tb.cols+" FROM "+tb.name)
		if err != nil {
			return false, err
		}
		names := strings.Split(tb.cols, ", ")
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")
		for rows.Next() {
			vals := make([]any, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return false, err
			}
			if _, err := tx.exec(ctx, "INSERT INTO "+tb.name+" ("+tb.cols+") VALUES ("+marks+")", vals...); err != nil {
				rows.Close()
				return false, fmt.Errorf("copy %s: %w", tb.name, err)
			}
			copied = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return false, err
		}
		rows.Close()
		if tb.name == "activity" || tb.name == "logs" || tb.name == "notifications" {
			// Continue identity sequences after the copied ids.
			table := s.prefix + tb.name
			if _, err := tx.Tx.ExecContext(ctx, "SELECT setval(pg_get_serial_sequence('"+table+"', 'id'), COALESCE((SELECT MAX(id) FROM "+table+"), 1), (SELECT COUNT(*) > 0 FROM "+table+"))"); err != nil {
				return false, err
			}
		}
	}
	if err := mark(tx); err != nil {
		return false, err
	}
	return copied, tx.Commit()
}

// AppSettings returns all saved key/value application settings for a tenant.
func (s *Store) AppSettings(ctx context.Context, tenantID string) (map[string]string, error) {
	if tenantID == "" {
		tenantID = DefaultTenant
	}
	rows, err := s.query(ctx, "SELECT key, value FROM app_settings WHERE tenant_id = ?", tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// PutAppSettings upserts tenant-scoped application settings.
func (s *Store) PutAppSettings(ctx context.Context, tenantID string, values map[string]string) error {
	if tenantID == "" {
		tenantID = DefaultTenant
	}
	now := time.Now().Unix()
	for k, v := range values {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if _, err := s.exec(ctx,
			"INSERT INTO app_settings (tenant_id, key, value, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT(tenant_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at",
			tenantID, k, v, now); err != nil {
			return err
		}
	}
	return nil
}
