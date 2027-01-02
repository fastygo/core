package appkit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	fgauth "github.com/fastygo/auth"
	_ "github.com/jackc/pgx/v5/stdlib"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/mail"
	_ "modernc.org/sqlite"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type authStore struct {
	db      *sql.DB
	dsn     string
	dialect fgauth.Dialect
	users   *fgauth.Users
	tokens  *fgauth.TokenGuard
}

func (a *authStore) Close() error {
	if a == nil || a.db == nil {
		return nil
	}
	return a.db.Close()
}

func openAuthStore(ctx context.Context, dataDir, dsn string, dev bool) (*authStore, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	var (
		raw     *sql.DB
		dialect fgauth.Dialect
		err     error
	)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		dialect = fgauth.Postgres
		raw, err = sql.Open("pgx", dsn)
	} else {
		dialect = fgauth.SQLite
		path := strings.TrimPrefix(dsn, "sqlite://")
		if path == "" {
			path = filepath.Join(dataDir, "auth.db")
		}
		raw, err = sql.Open("sqlite", path)
		if err == nil {
			raw.SetMaxOpenConns(1)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("open auth db: %w", err)
	}
	gate := trackingGate{inner: SharedWriteGate()}
	if err := fgauth.EnsureSystemTablesWithWriteGate(ctx, raw, dialect, gate); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("ensure auth tables: %w", err)
	}
	users := fgauth.NewUsers(raw, dialect)
	users.WriteGate = gate
	if dev {
		seeded, err := devAdminExists(ctx, raw, dialect)
		if err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("seed dev admin: %w", err)
		}
		if seeded {
			// The dev admin already exists. SeedDevAdmin would load it through
			// the user scanner, which decrypts users.two_factor with the
			// application encrypter, and startup and commands run before the
			// application scope exists. An existence check needs no decryption.
			dev = false
		}
	}
	if dev {
		if _, err := users.SeedDevAdmin(ctx, func(k string) string {
			switch k {
			case fgauth.DevSeedEnv:
				return "1"
			case "APP_ENV":
				return "local"
			default:
				return os.Getenv(k)
			}
		}); err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("seed dev admin: %w", err)
		}
	}
	tokens := fgauth.NewTokenGuard(raw, dialect, users, fgauth.TokenGuardOptions{
		TenantColumn:  true,
		RevokedColumn: true,
		WriteGate:     gate,
	})
	return &authStore{
		db:      raw,
		dsn:     dsn,
		dialect: dialect,
		users:   users,
		tokens:  tokens,
	}, nil
}

// migrateAuthUsersOps upgrades existing auth.db users who have the "admin" role
// (and not yet "ops") to include "ops", gated by SharedWriteGate.
func (a *authStore) migrateAuthUsersOps(ctx context.Context) error {
	if a == nil || a.db == nil {
		return nil
	}
	release, err := EnterWriteGate(ctx)
	if err != nil {
		return err
	}
	defer release()
	rows, err := a.db.QueryContext(ctx, "SELECT id, role FROM users")
	if err != nil {
		return err
	}
	type item struct {
		id   string
		role string
	}
	var updates []item
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			rows.Close()
			return err
		}
		parts := meta.SplitRoles(role)
		hasAdmin, hasOps := false, false
		for _, r := range parts {
			if r == panel.RoleAdmin {
				hasAdmin = true
			}
			if r == panel.RoleOps {
				hasOps = true
			}
		}
		if hasAdmin && !hasOps {
			updates = append(updates, item{id: id, role: meta.JoinRoles(append([]string{panel.RoleOps}, parts...))})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	q := "UPDATE users SET role = ? WHERE id = ?"
	if a.dialect == fgauth.Postgres {
		q = "UPDATE users SET role = $1 WHERE id = $2"
	}
	for _, u := range updates {
		if _, err := a.db.ExecContext(ctx, q, u.role, u.id); err != nil {
			return err
		}
	}
	return nil
}

// devAdminExists reports whether the dev admin (by login name or email) is
// already stored, without reading encrypted columns.
func devAdminExists(ctx context.Context, raw *sql.DB, dialect fgauth.Dialect) (bool, error) {
	query := "SELECT COUNT(*) FROM users WHERE name = ? OR email = ?"
	if dialect == fgauth.Postgres {
		query = "SELECT COUNT(*) FROM users WHERE name = $1 OR email = $2"
	}
	var n int
	if err := raw.QueryRowContext(ctx, query, fgauth.DevAdminLogin, fgauth.DevAdminEmail).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func ensureAppKey(dataDir string) (string, error) {
	if k := strings.TrimSpace(os.Getenv("APP_KEY")); k != "" {
		return k, nil
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return "", err
	}
	keyPath := filepath.Join(dataDir, ".app_key")
	if b, err := os.ReadFile(keyPath); err == nil {
		if k := strings.TrimSpace(string(b)); k != "" {
			return k, nil
		}
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	key := "base64:" + base64.StdEncoding.EncodeToString(raw[:])
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0o600); err != nil {
		return "", err
	}
	return key, nil
}

type fileMailTransport struct {
	mu   sync.Mutex
	path string
}

func (t *fileMailTransport) Send(_ context.Context, email *mail.Email) error {
	if email == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(t.path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(t.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	to := make([]string, 0, len(email.To))
	for _, a := range email.To {
		to = append(to, a.Email)
	}
	entry := fmt.Sprintf("--- %s ---\nTo: %s\nSubject: %s\n\n%s\n\n",
		time.Now().UTC().Format(time.RFC3339),
		strings.Join(to, ", "),
		email.Subject,
		email.Text,
	)
	if _, err := f.WriteString(entry); err != nil {
		return err
	}
	slog.Info("mail captured", "to", strings.Join(to, ","), "subject", email.Subject, "file", t.path)
	return nil
}

func loadSocialAuth(dataDir string, dev bool) (*panel.SocialAuth, error) {
	if path := env("ADMINITY_AUTH_CONFIG", ""); path != "" {
		return panel.LoadSocialAuth(path, os.Getenv, dev)
	}
	for _, path := range []string{"auth.config.json", filepath.Join(dataDir, "auth.config.json")} {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read auth config: %w", err)
		}
		return panel.LoadSocialAuth(path, os.Getenv, dev)
	}
	return nil, nil
}

func registerSocial(opts *laravel.Options, s *panel.SocialAuth) {
	if !s.Enabled() {
		return
	}
	previousRegister := opts.Register
	opts.Register = func(r *laravel.Registrar) error {
		if previousRegister != nil {
			if err := previousRegister(r); err != nil {
				return err
			}
		}
		return s.Register(r)
	}
	previousConfigure := opts.Configure
	opts.Configure = func(cfg *config.Config, e *config.Env) {
		if previousConfigure != nil {
			previousConfigure(cfg, e)
		}
		if err := s.ApplyBuiltin(&cfg.Social); err != nil {
			// NewOptions validates social configuration before startup. A later
			// failure is logged instead of panicking inside Configure, which
			// cannot return an error.
			slog.Error("apply social auth", "error", err)
		}
	}
}

func loadStartupSocialAuth(ctx context.Context, dataDir, metaDSN string, dev bool) (*panel.SocialAuth, error) {
	static, err := loadSocialAuth(dataDir, dev)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(metaDSN, "postgres://") && !strings.HasPrefix(metaDSN, "postgresql://") {
		path := strings.TrimPrefix(metaDSN, "sqlite://")
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return panel.TenantSocialAuth(ctx, static, nil, dev)
			}
			return nil, err
		}
	}
	m, err := openMeta(ctx, dataDir, metaDSN)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	return panel.TenantSocialAuth(ctx, static, m, dev)
}

func openMeta(ctx context.Context, dataDir, dsn string) (*meta.Store, error) {
	m, err := meta.OpenDSN(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if m.Dialect() == "postgres" {
		if _, err := m.ImportSQLite(ctx, filepath.Join(dataDir, "panel.db")); err != nil {
			_ = m.Close()
			return nil, fmt.Errorf("import panel.db: %w", err)
		}
	}
	return m, nil
}
