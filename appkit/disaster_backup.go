package appkit

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.laravel.com/console"
	_ "modernc.org/sqlite"
)

const disasterManifestVersion = 2

var requiredDisasterDBRoles = []string{"core", "meta", "auth"}

// DisasterFileEntry records a single file inside an installation disaster backup archive,
// including which logical roles it serves and its source-to-destination mapping.
type DisasterFileEntry struct {
	Name           string   `json:"name"`
	Size           int64    `json:"size"`
	SHA256         string   `json:"sha256"`
	Kind           string   `json:"kind"`                     // "sqlite", "config", or "key"
	Roles          []string `json:"roles,omitempty"`          // e.g. ["core"], ["meta"], ["auth"], ["tenants"], ["auth_config"]
	SourcePath     string   `json:"sourcePath,omitempty"`     // original absolute path on source installation
	TargetRel      string   `json:"targetRel,omitempty"`      // default relative destination inside TargetDir
	OutsideDataDir bool     `json:"outsideDataDir,omitempty"` // true when SourcePath was outside DataDir
}

// DisasterManifest describes an installation-wide disaster backup archive.
// This is distinct from per-tenant JSON exports: it captures every configured SQLite database
// (core data + media blobs, panel metadata, auth) as consistent online snapshots plus required
// installation configuration (such as tenants.json and auth.config.json) with SHA-256 checksums.
type DisasterManifest struct {
	Version        int                 `json:"version"`
	CreatedAt      string              `json:"createdAt"`
	AppVersion     string              `json:"appVersion"`
	DataDir        string              `json:"dataDir,omitempty"`
	AppKeyIncluded bool                `json:"appKeyIncluded"`
	RequiredRoles  []string            `json:"requiredRoles,omitempty"`
	Files          []DisasterFileEntry `json:"files"`
}

// DisasterBackupOptions configures CreateDisasterBackup.
type DisasterBackupOptions struct {
	DataDir    string
	OutputPath string
	// CoreDSN, MetaDSN, AuthDSN optionally override the active app DSNs.
	// When empty, they are derived from CoreDSN(DataDir), MetaDSN(DataDir), and AuthDSN(DataDir).
	CoreDSN string
	MetaDSN string
	AuthDSN string
	// TenantsPath and AuthConfigPath optionally override installation config file locations.
	// When empty, ADMINITY_TENANTS_CONFIG / <DataDir>/tenants.json and
	// ADMINITY_AUTH_CONFIG / <DataDir>/auth.config.json are checked.
	TenantsPath    string
	AuthConfigPath string
	// IncludeAppKey embeds .app_key inside the archive. By default this is false so
	// operators store .app_key / APP_KEY separately with restricted 0600 permissions.
	IncludeAppKey bool
}

// DisasterRestoreOptions configures RestoreDisasterBackup.
type DisasterRestoreOptions struct {
	InputPath string
	TargetDir string
	// CoreDSN, MetaDSN, AuthDSN optionally specify explicit target SQLite DSNs for each DB role.
	// When empty, each DB restores into TargetDir/<targetRel>.
	CoreDSN string
	MetaDSN string
	AuthDSN string
	// TenantsPath and AuthConfigPath optionally override where restored config files are written.
	TenantsPath    string
	AuthConfigPath string
	// KeyFile copies a separately stored .app_key into TargetDir with 0600 permissions.
	KeyFile string
	// AllowNewKey permits restoring without an .app_key (sessions/cookies will be invalidated).
	AllowNewKey bool
	// RevokeTokens revokes every API token after restore. Tokens issued before
	// the snapshot stay in the archive; revocations made after the snapshot are
	// otherwise lost.
	RevokeTokens bool
	// beforeCommit is an internal test hook injected after staging & verification,
	// right before or midway through committing files into TargetDir.
	BeforeCommit func(stagedDir, targetDir string) error
}

// resolveSQLitePath validates that dsn points to a local SQLite file and returns its cleaned absolute path.
// Non-SQLite DSNs (such as PostgreSQL) and in-memory SQLite DSNs return a clear error.
func resolveSQLitePath(role, dsn string) (string, error) {
	raw := strings.TrimSpace(dsn)
	if raw == "" {
		return "", fmt.Errorf("disaster backup: %s database DSN is empty", role)
	}
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return "", fmt.Errorf("disaster-backup/restore supports SQLite file databases only; %s DSN uses PostgreSQL (use pg_dump/pg_restore as documented in docs/disaster-recovery-postgres.md)", role)
	case strings.HasPrefix(lower, "memory://"), lower == ":memory:", strings.Contains(lower, "mode=memory"), strings.HasPrefix(lower, "file::memory:"):
		return "", fmt.Errorf("disaster-backup/restore does not support in-memory SQLite for %s database", role)
	}

	path := raw
	switch {
	case strings.HasPrefix(lower, "sqlite://"):
		path = raw[len("sqlite://"):]
	case strings.HasPrefix(lower, "sqlite:"):
		path = raw[len("sqlite:"):]
	case strings.HasPrefix(lower, "file://"):
		path = raw[len("file://"):]
	case strings.Contains(raw, "://"):
		scheme := strings.SplitN(lower, "://", 2)[0]
		return "", fmt.Errorf("disaster-backup/restore supports SQLite file databases only; unsupported %s DSN scheme %q", role, scheme)
	}

	if idx := strings.IndexByte(path, '?'); idx >= 0 {
		path = path[:idx]
	}
	path = strings.TrimSpace(path)
	if path == "" || path == ":memory:" {
		return "", fmt.Errorf("disaster-backup/restore: invalid SQLite path in %s DSN %q", role, dsn)
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("resolve %s database path %q: %w", role, path, err)
	}
	return abs, nil
}

func isWithinDir(baseDir, targetPath string) (string, bool) {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return "", false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return rel, true
}

func uniqueArchiveName(used map[string]bool, preferred, rolePrefix string) string {
	name := filepath.Base(preferred)
	if name == "" || name == "." || name == ".." || name == "manifest.json" || name == ".app_key" || used[name] {
		name = rolePrefix + "-" + filepath.Base(preferred)
	}
	for i := 2; used[name] || name == "manifest.json" || name == ".app_key"; i++ {
		name = fmt.Sprintf("%s-%d-%s", rolePrefix, i, filepath.Base(preferred))
	}
	used[name] = true
	return name
}

func sqliteIntegrityCheck(ctx context.Context, dbPath string) error {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", filepath.Base(dbPath), err)
	}
	defer db.Close()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("integrity_check %s: %w", filepath.Base(dbPath), err)
	}
	if !strings.EqualFold(strings.TrimSpace(result), "ok") {
		return fmt.Errorf("integrity_check %s failed: %s", filepath.Base(dbPath), result)
	}
	return nil
}

func hasRole(roles []string, want string) bool {
	for _, role := range roles {
		if role == want {
			return true
		}
	}
	return false
}

// scrubAuthSessions removes login sessions and remember-me tokens from an auth database.
// Missing tables or columns are ignored so older archives still restore.
func scrubAuthSessions(ctx context.Context, dbPath string) error {
	return scrubAuthSessionsDSN(ctx, dbPath)
}

// scrubAuthSessionsDSN clears sessions and remember-me tokens in a SQLite file
// or a PostgreSQL auth database. db may be a filesystem path or a DSN.
func scrubAuthSessionsDSN(ctx context.Context, dbRef string) error {
	raw := strings.TrimSpace(dbRef)
	postgres := strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://")
	var (
		db  *sql.DB
		err error
	)
	if postgres {
		db, err = sql.Open("pgx", raw)
	} else {
		path := strings.TrimPrefix(raw, "sqlite://")
		db, err = sql.Open("sqlite", path)
	}
	if err != nil {
		return fmt.Errorf("open auth database for session scrub: %w", err)
	}
	defer db.Close()
	if !postgres {
		db.SetMaxOpenConns(1)
	}
	var n int
	if postgres {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'sessions'").Scan(&n); err != nil {
			return fmt.Errorf("inspect sessions table: %w", err)
		}
	} else if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sessions'").Scan(&n); err != nil {
		return fmt.Errorf("inspect sessions table: %w", err)
	}
	if n > 0 {
		if _, err := db.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
			return fmt.Errorf("clear sessions: %w", err)
		}
	}
	if postgres {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'remember_token'").Scan(&n); err != nil {
			return fmt.Errorf("inspect remember_token column: %w", err)
		}
	} else if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'remember_token'").Scan(&n); err != nil {
		return fmt.Errorf("inspect remember_token column: %w", err)
	}
	if n > 0 {
		if _, err := db.ExecContext(ctx, "UPDATE users SET remember_token = NULL"); err != nil {
			return fmt.Errorf("clear remember tokens: %w", err)
		}
	}
	return nil
}

func snapshotSQLite(ctx context.Context, srcPath, dstPath string) error {
	db, err := sql.Open("sqlite", srcPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", filepath.Base(srcPath), err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	escaped := strings.ReplaceAll(dstPath, "'", "''")
	if _, err := db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return fmt.Errorf("vacuum into %s: %w", filepath.Base(dstPath), err)
	}
	return sqliteIntegrityCheck(ctx, dstPath)
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func copyFileWithMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// moveFileAtomic moves src to dst, falling back to copy-in-destination-dir + rename
// when src and dst live on different filesystems.
func moveFileAtomic(src, dst string, mode os.FileMode) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	tmp := dst + ".restore-tmp"
	if err := copyFileWithMode(src, tmp, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(src)
	return nil
}

// CreateDisasterBackup takes a consistent online snapshot of every configured SQLite database
// (core, meta, auth; deduplicating identical paths), includes required installation configuration
// files (tenants.json, auth.config.json when present), verifies SQLite integrity on each snapshot,
// computes SHA-256 checksums, records source-to-destination mapping in manifest.json, and writes
// an atomic .tar.gz archive.
func CreateDisasterBackup(ctx context.Context, cfg Config, opts DisasterBackupOptions) (DisasterManifest, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		return DisasterManifest{}, fmt.Errorf("data dir is required")
	}
	if strings.TrimSpace(opts.OutputPath) == "" {
		return DisasterManifest{}, fmt.Errorf("output path is required")
	}
	absDataDir, err := filepath.Abs(filepath.Clean(opts.DataDir))
	if err != nil {
		return DisasterManifest{}, fmt.Errorf("resolve data dir: %w", err)
	}

	coreDSN := strings.TrimSpace(opts.CoreDSN)
	if coreDSN == "" {
		coreDSN = cfg.coreDSNFor(absDataDir)
	}
	metaDSN := strings.TrimSpace(opts.MetaDSN)
	if metaDSN == "" {
		metaDSN = cfg.metaDSNFor(absDataDir)
	}
	authDSN := strings.TrimSpace(opts.AuthDSN)
	if authDSN == "" {
		authDSN = cfg.authDSNFor(absDataDir)
	}

	roleDSNs := []struct {
		role string
		dsn  string
	}{
		{"core", coreDSN},
		{"meta", metaDSN},
		{"auth", authDSN},
	}

	type resolvedDB struct {
		absPath string
		roles   []string
	}
	dbOrder := make([]string, 0, 3)
	dbByPath := make(map[string]*resolvedDB, 3)
	for _, item := range roleDSNs {
		p, err := resolveSQLitePath(item.role, item.dsn)
		if err != nil {
			return DisasterManifest{}, err
		}
		if existing, ok := dbByPath[p]; ok {
			existing.roles = append(existing.roles, item.role)
			continue
		}
		dbByPath[p] = &resolvedDB{absPath: p, roles: []string{item.role}}
		dbOrder = append(dbOrder, p)
	}

	staging, err := os.MkdirTemp("", "adminity-disaster-bk-*")
	if err != nil {
		return DisasterManifest{}, err
	}
	defer os.RemoveAll(staging)

	manifest := DisasterManifest{
		Version:        disasterManifestVersion,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		AppVersion:     cfg.version(),
		DataDir:        absDataDir,
		AppKeyIncluded: false,
		RequiredRoles:  append([]string(nil), requiredDisasterDBRoles...),
	}

	// Pause writers in this process, then take an exclusive SQLite lock on every
	// database before copying any of them. The exclusive lock also blocks writers
	// in another process, which the in-memory gate cannot reach.
	resume, err := SharedWriteGate().Pause(ctx)
	if err != nil {
		return DisasterManifest{}, fmt.Errorf("pause writes for disaster backup: %w", err)
	}
	defer resume()

	locks := make([]*sqliteExclusiveLock, 0, len(dbOrder))
	defer func() {
		for _, l := range locks {
			l.close()
		}
	}()
	lockByPath := map[string]*sqliteExclusiveLock{}
	for _, absPath := range dbOrder {
		if _, err := os.Stat(absPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return DisasterManifest{}, fmt.Errorf("required %s database not found at %s (run adminity:install first or check DSN configuration)", strings.Join(dbByPath[absPath].roles, "/"), absPath)
			}
			return DisasterManifest{}, fmt.Errorf("stat %s database %s: %w", strings.Join(dbByPath[absPath].roles, "/"), absPath, err)
		}
		lk, err := lockSQLiteExclusive(ctx, absPath)
		if err != nil {
			return DisasterManifest{}, err
		}
		locks = append(locks, lk)
		lockByPath[absPath] = lk
	}

	usedNames := map[string]bool{}
	for _, absPath := range dbOrder {
		info := dbByPath[absPath]
		if _, err := os.Stat(absPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return DisasterManifest{}, fmt.Errorf("required %s database not found at %s (run adminity:install first or check DSN configuration)", strings.Join(info.roles, "/"), absPath)
			}
			return DisasterManifest{}, fmt.Errorf("stat %s database %s: %w", strings.Join(info.roles, "/"), absPath, err)
		}
		archiveName := uniqueArchiveName(usedNames, absPath, info.roles[0])
		dst := filepath.Join(staging, archiveName)
		if err := lockByPath[absPath].snapshot(ctx, dst); err != nil {
			return DisasterManifest{}, err
		}
		if hasRole(info.roles, "auth") {
			if err := scrubAuthSessions(ctx, dst); err != nil {
				return DisasterManifest{}, err
			}
		}
		sum, size, err := sha256File(dst)
		if err != nil {
			return DisasterManifest{}, err
		}
		rel, inside := isWithinDir(absDataDir, absPath)
		targetRel := archiveName
		if inside && !strings.Contains(rel, string(os.PathSeparator)) {
			targetRel = rel
		}
		manifest.Files = append(manifest.Files, DisasterFileEntry{
			Name:           archiveName,
			Size:           size,
			SHA256:         sum,
			Kind:           "sqlite",
			Roles:          info.roles,
			SourcePath:     absPath,
			TargetRel:      targetRel,
			OutsideDataDir: !inside,
		})
	}

	// Include required installation configuration files (tenants.json, auth.config.json) when present.
	addConfig := func(role, defaultName, explicitPath, envVar string) error {
		p := strings.TrimSpace(explicitPath)
		explicit := p != ""
		if !explicit && envVar != "" {
			p = strings.TrimSpace(os.Getenv(envVar))
			explicit = p != ""
		}
		if !explicit {
			p = filepath.Join(absDataDir, defaultName)
		}
		absCfg, err := filepath.Abs(filepath.Clean(p))
		if err != nil {
			return fmt.Errorf("resolve %s config path %q: %w", role, p, err)
		}
		data, err := os.ReadFile(absCfg)
		if err != nil {
			if !explicit && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("read %s config %s: %w", role, absCfg, err)
		}
		archiveName := uniqueArchiveName(usedNames, defaultName, role)
		dst := filepath.Join(staging, archiveName)
		if err := os.WriteFile(dst, data, 0o640); err != nil {
			return err
		}
		sum, size, err := sha256File(dst)
		if err != nil {
			return err
		}
		_, inside := isWithinDir(absDataDir, absCfg)
		manifest.Files = append(manifest.Files, DisasterFileEntry{
			Name:           archiveName,
			Size:           size,
			SHA256:         sum,
			Kind:           "config",
			Roles:          []string{role},
			SourcePath:     absCfg,
			TargetRel:      defaultName,
			OutsideDataDir: !inside,
		})
		return nil
	}
	if err := addConfig("tenants", "tenants.json", opts.TenantsPath, "ADMINITY_TENANTS_CONFIG"); err != nil {
		return DisasterManifest{}, err
	}
	if err := addConfig("auth_config", "auth.config.json", opts.AuthConfigPath, "ADMINITY_AUTH_CONFIG"); err != nil {
		return DisasterManifest{}, err
	}

	if opts.IncludeAppKey {
		keySrc := filepath.Join(absDataDir, ".app_key")
		b, err := os.ReadFile(keySrc)
		if err != nil {
			return DisasterManifest{}, fmt.Errorf("read .app_key: %w", err)
		}
		keyDst := filepath.Join(staging, ".app_key")
		if err := os.WriteFile(keyDst, b, 0o600); err != nil {
			return DisasterManifest{}, err
		}
		sum, size, err := sha256File(keyDst)
		if err != nil {
			return DisasterManifest{}, err
		}
		manifest.AppKeyIncluded = true
		manifest.Files = append(manifest.Files, DisasterFileEntry{
			Name:       ".app_key",
			Size:       size,
			SHA256:     sum,
			Kind:       "key",
			Roles:      []string{"app_key"},
			SourcePath: keySrc,
			TargetRel:  ".app_key",
		})
	}

	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Name < manifest.Files[j].Name })
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return DisasterManifest{}, err
	}
	manifestPath := filepath.Join(staging, "manifest.json")
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		return DisasterManifest{}, err
	}

	if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0o750); err != nil {
		return DisasterManifest{}, err
	}
	tmpOut := opts.OutputPath + ".tmp"
	outFile, err := os.OpenFile(tmpOut, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return DisasterManifest{}, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpOut)
		}
	}()

	gz := gzip.NewWriter(outFile)
	tw := tar.NewWriter(gz)
	addFile := func(name, path string, mode int64) error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:    name,
			Mode:    mode,
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	}
	if err := addFile("manifest.json", manifestPath, 0o600); err != nil {
		_ = outFile.Close()
		return DisasterManifest{}, err
	}
	for _, entry := range manifest.Files {
		mode := int64(0o640)
		if entry.Kind == "key" {
			mode = 0o600
		}
		if err := addFile(entry.Name, filepath.Join(staging, entry.Name), mode); err != nil {
			_ = outFile.Close()
			return DisasterManifest{}, err
		}
	}
	if err := tw.Close(); err != nil {
		_ = outFile.Close()
		return DisasterManifest{}, err
	}
	if err := gz.Close(); err != nil {
		_ = outFile.Close()
		return DisasterManifest{}, err
	}
	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		return DisasterManifest{}, err
	}
	if err := outFile.Close(); err != nil {
		return DisasterManifest{}, err
	}
	if err := os.Rename(tmpOut, opts.OutputPath); err != nil {
		return DisasterManifest{}, err
	}
	cleanupTmp = false
	return manifest, nil
}

// RestoreDisasterBackup verifies an installation disaster backup archive in a staging
// directory (manifest version, required database roles core/meta/auth, SHA-256 checksums,
// SQLite PRAGMA integrity_check on every DB) and commits every file atomically to its
// configured destination. On any error, all destinations are rolled back to their exact
// prior state with zero partial files left behind.
func RestoreDisasterBackup(ctx context.Context, opts DisasterRestoreOptions) error {
	_, err := RestoreDisasterBackupReport(ctx, opts)
	return err
}

// DisasterRestoreReport describes a completed disaster restore.
type DisasterRestoreReport struct {
	SnapshotTime  string
	Warning       string
	TokensRevoked bool
}

// RestoreDisasterBackupReport restores an archive and reports the snapshot time.
func RestoreDisasterBackupReport(ctx context.Context, opts DisasterRestoreOptions) (DisasterRestoreReport, error) {
	report := DisasterRestoreReport{}
	if strings.TrimSpace(opts.InputPath) == "" {
		return DisasterRestoreReport{}, fmt.Errorf("input archive path is required")
	}
	if strings.TrimSpace(opts.TargetDir) == "" {
		return DisasterRestoreReport{}, fmt.Errorf("target dir is required")
	}
	absTargetDir, err := filepath.Abs(filepath.Clean(opts.TargetDir))
	if err != nil {
		return DisasterRestoreReport{}, fmt.Errorf("resolve target dir: %w", err)
	}
	if err := os.MkdirAll(absTargetDir, 0o750); err != nil {
		return DisasterRestoreReport{}, err
	}
	staging, err := os.MkdirTemp(absTargetDir, ".restore-staging-*")
	if err != nil {
		return DisasterRestoreReport{}, err
	}
	defer os.RemoveAll(staging)

	// Validate any explicit target DSNs upfront before touching disk.
	explicitDBTargets := map[string]string{}
	for _, pair := range []struct {
		role string
		dsn  string
	}{
		{"core", opts.CoreDSN},
		{"meta", opts.MetaDSN},
		{"auth", opts.AuthDSN},
	} {
		if strings.TrimSpace(pair.dsn) == "" {
			continue
		}
		p, err := resolveSQLitePath(pair.role, pair.dsn)
		if err != nil {
			return DisasterRestoreReport{}, err
		}
		explicitDBTargets[pair.role] = p
	}

	inFile, err := os.Open(opts.InputPath)
	if err != nil {
		return DisasterRestoreReport{}, fmt.Errorf("open archive: %w", err)
	}
	defer inFile.Close()

	gz, err := gzip.NewReader(inFile)
	if err != nil {
		return DisasterRestoreReport{}, fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return DisasterRestoreReport{}, fmt.Errorf("read archive: %w", err)
		}
		clean := filepath.Base(hdr.Name)
		if clean == "." || clean == ".." || clean != hdr.Name {
			return DisasterRestoreReport{}, fmt.Errorf("invalid archive entry name %q", hdr.Name)
		}
		dst := filepath.Join(staging, clean)
		mode := os.FileMode(0o640)
		if clean == ".app_key" || clean == "manifest.json" {
			mode = 0o600
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			return DisasterRestoreReport{}, err
		}
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return DisasterRestoreReport{}, err
		}
		if err := out.Close(); err != nil {
			return DisasterRestoreReport{}, err
		}
	}

	manifestBytes, err := os.ReadFile(filepath.Join(staging, "manifest.json"))
	if err != nil {
		return DisasterRestoreReport{}, fmt.Errorf("archive missing manifest.json: %w", err)
	}
	var manifest DisasterManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return DisasterRestoreReport{}, fmt.Errorf("invalid manifest.json: %w", err)
	}
	if manifest.Version == 1 {
		migrated, err := migrateDisasterManifestV1(manifest, staging)
		if err != nil {
			return DisasterRestoreReport{}, err
		}
		manifest = migrated
	} else if manifest.Version != disasterManifestVersion {
		return DisasterRestoreReport{}, fmt.Errorf("unsupported disaster backup version %d (expected %d)", manifest.Version, disasterManifestVersion)
	}
	if len(manifest.Files) == 0 {
		return DisasterRestoreReport{}, fmt.Errorf("disaster backup manifest lists no files")
	}

	coveredRoles := map[string]bool{}
	for _, entry := range manifest.Files {
		clean := filepath.Base(entry.Name)
		if clean == "." || clean == ".." || clean != entry.Name {
			return DisasterRestoreReport{}, fmt.Errorf("invalid manifest entry name %q", entry.Name)
		}
		p := filepath.Join(staging, clean)
		sum, size, err := sha256File(p)
		if err != nil {
			return DisasterRestoreReport{}, fmt.Errorf("missing archive file %s: %w", entry.Name, err)
		}
		if size != entry.Size || !strings.EqualFold(sum, entry.SHA256) {
			return DisasterRestoreReport{}, fmt.Errorf("checksum mismatch for %s", entry.Name)
		}
		if entry.Kind == "sqlite" {
			if err := sqliteIntegrityCheck(ctx, p); err != nil {
				return DisasterRestoreReport{}, err
			}
			for _, r := range entry.Roles {
				coveredRoles[r] = true
			}
		}
	}

	// Ensure every required database role is present in the archive.
	for _, reqRole := range requiredDisasterDBRoles {
		if !coveredRoles[reqRole] {
			return DisasterRestoreReport{}, fmt.Errorf("disaster backup archive is incomplete: missing required %q database role", reqRole)
		}
	}

	// Handle .app_key: prefer explicit KeyFile, then embedded key, then APP_KEY env.
	haveKey := manifest.AppKeyIncluded
	if strings.TrimSpace(opts.KeyFile) != "" {
		b, err := os.ReadFile(opts.KeyFile)
		if err != nil {
			return DisasterRestoreReport{}, fmt.Errorf("read key file: %w", err)
		}
		if strings.TrimSpace(string(b)) == "" {
			return DisasterRestoreReport{}, fmt.Errorf("key file %s is empty", opts.KeyFile)
		}
		if err := os.WriteFile(filepath.Join(staging, ".app_key"), b, 0o600); err != nil {
			return DisasterRestoreReport{}, err
		}
		haveKey = true
	}
	if !haveKey && strings.TrimSpace(os.Getenv("APP_KEY")) == "" && !opts.AllowNewKey {
		return DisasterRestoreReport{}, fmt.Errorf("app key not present in archive and no --key-file or APP_KEY provided (pass --allow-new-key to generate a new key)")
	}

	// Build concrete restore plan: (stagedSrc -> dstPath).
	type restoreItem struct {
		stagedSrc string
		dstPath   string
		mode      os.FileMode
		isSQLite  bool
	}
	plan := make([]restoreItem, 0, len(manifest.Files)+1)
	authTargets := map[string]bool{}
	seenDst := map[string]string{}
	addTarget := func(stagedSrc, dstPath string, mode os.FileMode, isSQLite bool) error {
		absDst, err := filepath.Abs(filepath.Clean(dstPath))
		if err != nil {
			return err
		}
		if prev, ok := seenDst[absDst]; ok {
			if prev == stagedSrc {
				return nil
			}
			same, err := sameFileContents(prev, stagedSrc)
			if err != nil {
				return err
			}
			if same {
				return nil
			}
			return fmt.Errorf("restore maps different source files to the same target path %s; refusing to overwrite one database with another", absDst)
		}
		seenDst[absDst] = stagedSrc
		plan = append(plan, restoreItem{
			stagedSrc: stagedSrc,
			dstPath:   absDst,
			mode:      mode,
			isSQLite:  isSQLite,
		})
		return nil
	}

	for _, entry := range manifest.Files {
		staged := filepath.Join(staging, entry.Name)
		relName := filepath.Base(entry.TargetRel)
		if relName == "" || relName == "." || relName == ".." {
			relName = entry.Name
		}
		switch entry.Kind {
		case "sqlite":
			var dsts []string
			seenForEntry := map[string]bool{}
			for _, role := range entry.Roles {
				dst := filepath.Join(absTargetDir, relName)
				if explicit, ok := explicitDBTargets[role]; ok {
					dst = explicit
				}
				if role == "auth" {
					if abs, err := filepath.Abs(filepath.Clean(dst)); err == nil {
						authTargets[abs] = true
					}
				}
				if !seenForEntry[dst] {
					seenForEntry[dst] = true
					dsts = append(dsts, dst)
				}
			}
			if len(dsts) == 0 {
				dsts = []string{filepath.Join(absTargetDir, relName)}
			}
			for i, dst := range dsts {
				src := staged
				if i > 0 {
					// Duplicate staged file when a shared source DB is split across distinct target paths.
					dup := filepath.Join(staging, fmt.Sprintf(".dup-%d-%s", i, entry.Name))
					if err := copyFileWithMode(staged, dup, 0o640); err != nil {
						return DisasterRestoreReport{}, err
					}
					src = dup
				}
				if err := addTarget(src, dst, 0o640, true); err != nil {
					return DisasterRestoreReport{}, err
				}
			}
		case "config":
			dst := filepath.Join(absTargetDir, relName)
			if len(entry.Roles) > 0 {
				switch entry.Roles[0] {
				case "tenants":
					if strings.TrimSpace(opts.TenantsPath) != "" {
						dst = opts.TenantsPath
					}
				case "auth_config":
					if strings.TrimSpace(opts.AuthConfigPath) != "" {
						dst = opts.AuthConfigPath
					}
				}
			}
			if err := addTarget(staged, dst, 0o640, false); err != nil {
				return DisasterRestoreReport{}, err
			}
		case "key":
			if err := addTarget(staged, filepath.Join(absTargetDir, ".app_key"), 0o600, false); err != nil {
				return DisasterRestoreReport{}, err
			}
		}
	}
	if strings.TrimSpace(opts.KeyFile) != "" && !manifest.AppKeyIncluded {
		if err := addTarget(filepath.Join(staging, ".app_key"), filepath.Join(absTargetDir, ".app_key"), 0o600, false); err != nil {
			return DisasterRestoreReport{}, err
		}
	}

	// Prepare rollback directory for atomic swap.
	rollbackDir, err := os.MkdirTemp(absTargetDir, ".restore-rollback-*")
	if err != nil {
		return DisasterRestoreReport{}, err
	}
	defer os.RemoveAll(rollbackDir)

	type movedPair struct {
		dstPath   string
		backupRef string
		mode      os.FileMode
		hadPrev   bool
		installed bool
	}
	applied := make([]movedPair, 0, len(plan))
	rollback := func() {
		for i := len(applied) - 1; i >= 0; i-- {
			m := applied[i]
			if m.installed {
				_ = os.Remove(m.dstPath)
			}
			if m.hadPrev {
				_ = moveFileAtomic(m.backupRef, m.dstPath, m.mode)
			}
		}
	}

	for idx, item := range plan {
		if idx == len(plan)/2 && opts.BeforeCommit != nil {
			if err := opts.BeforeCommit(staging, absTargetDir); err != nil {
				rollback()
				return DisasterRestoreReport{}, fmt.Errorf("restore interrupted midway: %w", err)
			}
		}
		if err := os.MkdirAll(filepath.Dir(item.dstPath), 0o750); err != nil {
			rollback()
			return DisasterRestoreReport{}, fmt.Errorf("create target dir for %s: %w", item.dstPath, err)
		}
		rec := movedPair{
			dstPath:   item.dstPath,
			backupRef: filepath.Join(rollbackDir, fmt.Sprintf("%03d-%s", idx, filepath.Base(item.dstPath))),
			mode:      item.mode,
		}
		if _, err := os.Stat(item.dstPath); err == nil {
			if err := moveFileAtomic(item.dstPath, rec.backupRef, item.mode); err != nil {
				rollback()
				return DisasterRestoreReport{}, fmt.Errorf("backup existing %s: %w", item.dstPath, err)
			}
			rec.hadPrev = true
		}
		if item.isSQLite {
			_ = os.Remove(item.dstPath + "-wal")
			_ = os.Remove(item.dstPath + "-shm")
		}
		if err := moveFileAtomic(item.stagedSrc, item.dstPath, item.mode); err != nil {
			applied = append(applied, rec)
			rollback()
			return DisasterRestoreReport{}, fmt.Errorf("commit %s: %w", item.dstPath, err)
		}
		rec.installed = true
		applied = append(applied, rec)
	}
	for dst := range authTargets {
		if err := scrubAuthSessions(ctx, dst); err != nil {
			rollback()
			return DisasterRestoreReport{}, fmt.Errorf("clear restored sessions: %w", err)
		}
		if opts.RevokeTokens {
			if err := revokeRestoredAPITokens(ctx, dst); err != nil {
				rollback()
				return DisasterRestoreReport{}, err
			}
		}
	}
	report.SnapshotTime = manifest.CreatedAt
	report.TokensRevoked = opts.RevokeTokens
	report.Warning = restoreTokenWarning(manifest.CreatedAt)
	if opts.RevokeTokens {
		report.Warning = "Snapshot time: " + manifest.CreatedAt + ". Every restored API token was revoked."
	}
	return report, nil
}

// disasterBackupCmd implements adminity:disaster-backup.
type disasterBackupCmd struct {
	cfg        Config
	output     string
	includeKey bool
}

func (c *disasterBackupCmd) Name() string { return c.cfg.appName() + ":disaster-backup" }
func (*disasterBackupCmd) Description() string {
	return "Create a consistent installation disaster backup (.tar.gz) of all configured SQLite DBs and config with integrity checks"
}

func (c *disasterBackupCmd) Flags(fs *flag.FlagSet) {
	fs.StringVar(&c.output, "output", "", "output .tar.gz path (default <data>/disaster-backups/disaster-<timestamp>.tar.gz)")
	fs.BoolVar(&c.includeKey, "include-key", false, "include .app_key in the archive (recommended: keep .app_key in a separate restricted secret store)")
}

func (c *disasterBackupCmd) Run(ctx context.Context, out *console.Console) error {
	dataDir := c.cfg.dataDir()
	outPath := strings.TrimSpace(c.output)
	if outPath == "" {
		outPath = filepath.Join(dataDir, "disaster-backups", "disaster-"+time.Now().UTC().Format("20060102-150405")+".tar.gz")
	}
	m, err := CreateDisasterBackup(ctx, c.cfg, DisasterBackupOptions{
		DataDir:       dataDir,
		OutputPath:    outPath,
		IncludeAppKey: c.includeKey,
	})
	if err != nil {
		return err
	}
	out.Successf("Wrote installation disaster backup %s (%d files, appKeyIncluded=%v).", outPath, len(m.Files), m.AppKeyIncluded)
	if !m.AppKeyIncluded {
		out.Info("Note: .app_key was NOT embedded. Back up .app_key (0600) or APP_KEY separately in a restricted secret store.")
	}
	return nil
}

// disasterRestoreCmd implements adminity:disaster-restore.
type disasterRestoreCmd struct {
	cfg           Config
	input         string
	target        string
	dsn           string
	metaDSN       string
	authDSN       string
	tenantsConfig string
	authConfig    string
	keyFile       string
	allowNewKey   bool
	revokeTokens  bool
}

func (c *disasterRestoreCmd) Name() string { return c.cfg.appName() + ":disaster-restore" }
func (*disasterRestoreCmd) Description() string {
	return "Atomically verify and restore an installation disaster backup (.tar.gz) into a target data directory"
}

func (c *disasterRestoreCmd) Flags(fs *flag.FlagSet) {
	fs.StringVar(&c.input, "input", "", "path to disaster backup .tar.gz archive")
	fs.StringVar(&c.target, "target", "", "target data directory (defaults to ADMINITY_DATA; when set without --dsn/--meta-dsn/--auth-dsn, restores all DBs inside target)")
	fs.StringVar(&c.dsn, "dsn", "", "explicit target SQLite DSN for the core database")
	fs.StringVar(&c.metaDSN, "meta-dsn", "", "explicit target SQLite DSN for the panel metadata database")
	fs.StringVar(&c.authDSN, "auth-dsn", "", "explicit target SQLite DSN for the auth database")
	fs.StringVar(&c.tenantsConfig, "tenants-config", "", "explicit target path for tenants.json")
	fs.StringVar(&c.authConfig, "auth-config", "", "explicit target path for auth.config.json")
	fs.StringVar(&c.keyFile, "key-file", "", "path to separately backed-up .app_key file (0600)")
	fs.BoolVar(&c.allowNewKey, "allow-new-key", false, "allow restoring without .app_key (existing sessions will be invalidated)")
	fs.BoolVar(&c.revokeTokens, "revoke-tokens", false, "revoke every restored API token")
}

func (c *disasterRestoreCmd) Run(ctx context.Context, out *console.Console) error {
	explicitTarget := strings.TrimSpace(c.target) != ""
	target := strings.TrimSpace(c.target)
	if target == "" {
		target = c.cfg.dataDir()
	}
	opts := DisasterRestoreOptions{
		InputPath:      c.input,
		TargetDir:      target,
		CoreDSN:        strings.TrimSpace(c.dsn),
		MetaDSN:        strings.TrimSpace(c.metaDSN),
		AuthDSN:        strings.TrimSpace(c.authDSN),
		TenantsPath:    strings.TrimSpace(c.tenantsConfig),
		AuthConfigPath: strings.TrimSpace(c.authConfig),
		KeyFile:        c.keyFile,
		AllowNewKey:    c.allowNewKey,
		RevokeTokens:   c.revokeTokens,
	}
	// When --target is not explicitly passed, restore to the active environment's configured DSNs and config paths.
	if !explicitTarget {
		if opts.CoreDSN == "" {
			opts.CoreDSN = c.cfg.coreDSNFor(target)
		}
		if opts.MetaDSN == "" {
			opts.MetaDSN = c.cfg.metaDSNFor(target)
		}
		if opts.AuthDSN == "" {
			opts.AuthDSN = c.cfg.authDSNFor(target)
		}
		if opts.TenantsPath == "" {
			opts.TenantsPath = strings.TrimSpace(os.Getenv("ADMINITY_TENANTS_CONFIG"))
		}
		if opts.AuthConfigPath == "" {
			opts.AuthConfigPath = strings.TrimSpace(os.Getenv("ADMINITY_AUTH_CONFIG"))
		}
	}
	report, err := RestoreDisasterBackupReport(ctx, opts)
	if err != nil {
		return err
	}
	out.Successf("Restored installation disaster backup into %s.", target)
	out.Infof("Snapshot time: %s", report.SnapshotTime)
	out.Infof("%s", report.Warning)
	return nil
}
