package appkit

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	fgauth "github.com/fastygo/auth"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/mail"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/mount"
	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"
	"github.com/fastygo/server/pkg/store/factory"
	"github.com/fastygo/server/pkg/store/sqlstore"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/storage"
)

// Config configures a fastygo/core application built with appkit.
type Config struct {
	AppName       string
	Brand         string
	Version       string
	Path          string
	DataDir       string
	DSN           string
	MetaDSN       string
	AuthDSN       string
	AppURL        string
	MailLogPath   string
	Dev           *bool
	Demo          *bool
	Tenancy       TenancyProvider
	Modules       []Module
	UI            fs.FS
	ExtraCommands []laravel.Command
	// OnOpenStore is an optional hook for callers that need access to the underlying SQLStore
	// when a module wraps ports.Store.
	OnOpenStore func(rt *Runtime, wrapped ports.Store)
	// IdleTimeout ends a panel session after this period without requests. Zero keeps the default (30m).
	IdleTimeout time.Duration
	// MaxRequestBytes limits request bodies of the panel API, module routes and MCP.
	// Zero reads ADMINITY_MAX_REQUEST_BYTES, and zero there uses the default (1 MiB).
	MaxRequestBytes int64
	// MaxSnapshotBytes limits CSV imports. Zero reads ADMINITY_MAX_SNAPSHOT_BYTES,
	// and zero there uses the default (256 MiB).
	MaxSnapshotBytes int64
	// MaxSnapshotImports limits concurrent CSV imports. Zero reads
	// ADMINITY_MAX_SNAPSHOT_IMPORTS, and zero there uses the default (1).
	MaxSnapshotImports int
	// SnapshotExportWait is how long a snapshot export may wait for a slot.
	// Zero reads ADMINITY_SNAPSHOT_EXPORT_WAIT, and zero there uses the default (5s).
	// The panel does not mount the fastygo/server snapshot export endpoint;
	// the value is validated at startup so a bad setting fails before serving.
	SnapshotExportWait time.Duration
	// RequestBodyIdleTimeout, RequestBodyWindow and RequestBodyMinBytes are the
	// progress deadlines for ordinary request bodies. Zero reads the matching
	// ADMINITY_ environment variable. They are validated at startup.
	RequestBodyIdleTimeout time.Duration
	RequestBodyWindow      time.Duration
	RequestBodyMinBytes    int64
	// SnapshotImportIdleTimeout, SnapshotImportWindow and SnapshotImportMinBytes
	// are the progress deadlines for large imports. Zero reads the matching
	// ADMINITY_ environment variable. They are validated at startup.
	SnapshotImportIdleTimeout time.Duration
	SnapshotImportWindow      time.Duration
	SnapshotImportMinBytes    int64
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// DevMode reports whether development mode is enabled via ADMINITY_ENV or APP_ENV.
func DevMode() bool {
	v := strings.ToLower(env("ADMINITY_ENV", env("APP_ENV", "production")))
	return v == "dev" || v == "development" || v == "local"
}

func (c Config) appName() string {
	if v := strings.TrimSpace(c.AppName); v != "" {
		return v
	}
	return "adminity"
}

func (c Config) brand() string {
	if v := strings.TrimSpace(c.Brand); v != "" {
		return v
	}
	if v := env("ADMINITY_BRAND", ""); v != "" {
		return v
	}
	name := c.appName()
	return strings.ToUpper(name[:1]) + name[1:]
}

func (c Config) version() string {
	if v := strings.TrimSpace(c.Version); v != "" {
		return v
	}
	return "0.1.0-dev"
}

func (c Config) panelPath() string {
	if v := strings.TrimSpace(c.Path); v != "" {
		return v
	}
	return env("ADMINITY_PATH", "/admin")
}

func (c Config) dataDir() string {
	if v := strings.TrimSpace(c.DataDir); v != "" {
		return v
	}
	return env("ADMINITY_DATA", "data")
}

func (c Config) coreDSN() string {
	if v := strings.TrimSpace(c.DSN); v != "" {
		return v
	}
	return env("ADMINITY_DSN", "sqlite://"+filepath.Join(c.dataDir(), c.appName()+".db"))
}

func (c Config) metaDSN() string {
	if v := strings.TrimSpace(c.MetaDSN); v != "" {
		return v
	}
	if v := env("ADMINITY_META_DSN", ""); v != "" {
		return v
	}
	core := c.coreDSN()
	if strings.HasPrefix(core, "postgres://") || strings.HasPrefix(core, "postgresql://") {
		return core
	}
	return "sqlite://" + filepath.Join(c.dataDir(), "panel.db")
}

func (c Config) authDSN() string {
	if v := strings.TrimSpace(c.AuthDSN); v != "" {
		return v
	}
	if v := env("ADMINITY_AUTH_DSN", ""); v != "" {
		return v
	}
	core := c.coreDSN()
	if strings.HasPrefix(core, "postgres://") || strings.HasPrefix(core, "postgresql://") {
		return core
	}
	return "sqlite://" + filepath.Join(c.dataDir(), "auth.db")
}

func (c Config) coreDSNFor(dataDir string) string {
	if v := strings.TrimSpace(c.DSN); v != "" {
		return v
	}
	return env("ADMINITY_DSN", "sqlite://"+filepath.Join(dataDir, c.appName()+".db"))
}

func (c Config) metaDSNFor(dataDir string) string {
	if v := strings.TrimSpace(c.MetaDSN); v != "" {
		return v
	}
	if v := env("ADMINITY_META_DSN", ""); v != "" {
		return v
	}
	core := c.coreDSNFor(dataDir)
	if strings.HasPrefix(core, "postgres://") || strings.HasPrefix(core, "postgresql://") {
		return core
	}
	return "sqlite://" + filepath.Join(dataDir, "panel.db")
}

func (c Config) authDSNFor(dataDir string) string {
	if v := strings.TrimSpace(c.AuthDSN); v != "" {
		return v
	}
	if v := env("ADMINITY_AUTH_DSN", ""); v != "" {
		return v
	}
	core := c.coreDSNFor(dataDir)
	if strings.HasPrefix(core, "postgres://") || strings.HasPrefix(core, "postgresql://") {
		return core
	}
	return "sqlite://" + filepath.Join(dataDir, "auth.db")
}

func (c Config) devMode() bool {
	if c.Dev != nil {
		return *c.Dev
	}
	return DevMode()
}

func (c Config) demoMode() bool {
	if c.Demo != nil {
		return *c.Demo
	}
	return c.devMode() && env("ADMINITY_DEMO", "1") == "1"
}

func (c Config) appURL() string {
	if v := strings.TrimSpace(c.AppURL); v != "" {
		return v
	}
	return env("APP_URL", "http://localhost:8000")
}

func (c Config) mailLogPath() string {
	if v := strings.TrimSpace(c.MailLogPath); v != "" {
		return v
	}
	return env("ADMINITY_MAIL_LOG", filepath.Join(c.dataDir(), "mail.log"))
}

// Runtime holds an opened application's stores, auth, panel, and module background jobs.
type Runtime struct {
	Config      Config
	DataDir     string
	Svc         *service.CoreService
	Meta        *meta.Store
	Users       *fgauth.Users
	Tokens      *fgauth.TokenGuard
	Panel       *panel.Panel
	SQLStore    SQLStore
	WriteGate   *sqlstore.PauseGate
	Media       ports.MediaStore
	auth        *authStore
	tenants     *tenantsReloader
	httpHandler http.Handler
	jobsMu      sync.Mutex
	jobStops    []func()
	close       []func() error
}

// Close stops background jobs and closes all open databases.
func (rt *Runtime) Close() error {
	rt.jobsMu.Lock()
	stops := rt.jobStops
	rt.jobStops = nil
	rt.jobsMu.Unlock()
	for _, stop := range stops {
		if stop != nil {
			stop()
		}
	}
	for _, fn := range rt.close {
		if fn != nil {
			_ = fn()
		}
	}
	return nil
}

// StartJobs starts all background jobs declared by registered modules.
func (rt *Runtime) StartJobs(ctx context.Context) error {
	for _, m := range rt.Config.Modules {
		for _, j := range m.Jobs {
			if j.Start == nil {
				continue
			}
			stop, err := j.Start(ctx, rt)
			if err != nil {
				return fmt.Errorf("module %q job %q: %w", m.Name, j.Name, err)
			}
			if stop != nil {
				rt.jobsMu.Lock()
				rt.jobStops = append(rt.jobStops, stop)
				rt.jobsMu.Unlock()
			}
		}
	}
	return nil
}

// OpenStores validates modules, opens core/meta/auth stores, and registers module server hooks.
func OpenStores(ctx context.Context, cfg Config) (*Runtime, error) {
	if err := ValidateModules(cfg.Modules); err != nil {
		return nil, err
	}
	dataDir := cfg.dataDir()
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	gate := SharedWriteGate()
	var st ports.Store
	var err error
	if sqlStoreDSN(cfg.coreDSN()) {
		st, err = factory.OpenWithOptions(ctx, cfg.coreDSN(), sqlstore.WithWriteGate(trackingGate{inner: gate}))
	} else {
		st, err = factory.Open(ctx, cfg.coreDSN())
	}
	if err != nil {
		return nil, err
	}
	original := st
	sqlSt := asSQLStore(st)
	for _, m := range cfg.Modules {
		if m.WrapStore != nil {
			st = m.WrapStore(st)
		}
	}
	svc := service.NewCoreService(st, st, st, st, st)
	metaStore, err := openMeta(ctx, dataDir, cfg.metaDSN())
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	metaStore.SetWriteGate(trackingGate{inner: gate})
	authDB, err := openAuthStore(ctx, dataDir, cfg.authDSN(), cfg.devMode())
	if err != nil {
		_ = metaStore.Close()
		_ = st.Close()
		return nil, err
	}
	metaStore.SetAuthRoleReader(authDB.operatorAccounts)
	metaStore.SetAuthRoleWriter(authDB.prepareUserRole)
	metaStore.SetAuthRoleRestore(authDB.restoreUserRoles)
	rt := &Runtime{
		Config:    cfg,
		DataDir:   dataDir,
		Svc:       svc,
		Meta:      metaStore,
		Users:     authDB.users,
		Tokens:    authDB.tokens,
		SQLStore:  sqlSt,
		WriteGate: gate,
		Media:     original,
		auth:      authDB,
		close:     []func() error{st.Close, metaStore.Close, authDB.Close},
	}
	if cfg.OnOpenStore != nil {
		cfg.OnOpenStore(rt, st)
	}
	for _, m := range cfg.Modules {
		if m.RegisterServer != nil {
			if err := m.RegisterServer(ctx, rt, st); err != nil {
				_ = rt.Close()
				return nil, fmt.Errorf("module %q register server: %w", m.Name, err)
			}
		}
	}
	return rt, nil
}

// EnsureSchemas creates empty datasets for all declared module schemas (and any extra tenant datasets)
// and mounts their declared fastygo/server modules without inserting demo records.
func EnsureSchemas(ctx context.Context, svc *service.CoreService, mods []Module, extraDatasets []string) error {
	admin := domain.OfflinePrincipal{}
	existing, err := svc.ListDatasets(ctx, admin)
	if err != nil {
		return err
	}
	have := make(map[string]bool, len(existing))
	for _, d := range existing {
		have[d.ID] = true
	}
	var primarySchema *Schema
	for i := range mods {
		for j := range mods[i].Schemas {
			sc := mods[i].Schemas[j]
			if primarySchema == nil {
				cp := sc
				primarySchema = &cp
			}
			if !have[sc.Dataset] {
				if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{
					ID:          sc.Dataset,
					Name:        sc.Dataset,
					EntityModel: sc.EntityModel,
				}); err != nil {
					return err
				}
				have[sc.Dataset] = true
			}
			if sc.ModuleID != "" {
				if err := mount.MountModules(ctx, svc, map[string][]string{sc.Dataset: {sc.ModuleID}}); err != nil {
					return err
				}
			}
		}
	}
	if primarySchema != nil {
		for _, ds := range extraDatasets {
			if ds == "" || have[ds] {
				continue
			}
			if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{
				ID:          ds,
				Name:        ds,
				EntityModel: primarySchema.EntityModel,
			}); err != nil {
				return err
			}
			have[ds] = true
			if primarySchema.ModuleID != "" {
				if err := mount.MountModules(ctx, svc, map[string][]string{ds: {primarySchema.ModuleID}}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resolveTenancyProvider(cfg Config) (TenancyProvider, error) {
	if cfg.Tenancy != nil {
		return cfg.Tenancy, nil
	}
	t, err := LoadTenantsFile(cfg.dataDir())
	if err != nil || t == nil {
		return nil, err
	}
	return t, nil
}

func mergedTenantScoped(mods []Module) map[string]bool {
	out := map[string]bool{}
	for _, m := range mods {
		for k, v := range m.TenantScoped {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Install initializes databases, provisions module schemas, optionally seeds demo data, and runs migrations.
func Install(ctx context.Context, cfg Config, demo bool) error {
	tp, err := resolveTenancyProvider(cfg)
	if err != nil {
		return err
	}
	rt, err := OpenStores(ctx, cfg)
	if err != nil {
		return err
	}
	defer rt.Close()

	var extraDS []string
	if tp != nil {
		extraDS = tp.Datasets()
	}
	if demo {
		for _, m := range cfg.Modules {
			if m.SeedDemo != nil {
				if err := m.SeedDemo(ctx, rt.Svc); err != nil {
					return fmt.Errorf("module %q seed demo: %w", m.Name, err)
				}
			}
		}
		if len(extraDS) > 0 {
			if err := EnsureSchemas(ctx, rt.Svc, cfg.Modules, extraDS); err != nil {
				return err
			}
		}
	} else {
		if err := EnsureSchemas(ctx, rt.Svc, cfg.Modules, extraDS); err != nil {
			return err
		}
	}

	if cfg.demoMode() {
		if tenants, err := LoadTenantsFile(cfg.dataDir()); err != nil {
			return err
		} else if id := columnTenantID(tenants); id != "" {
			col := "tenant_id"
			if tenants != nil && strings.TrimSpace(tenants.Column) != "" {
				col = strings.TrimSpace(tenants.Column)
			}
			if err := stampDemoColumnTenant(ctx, rt, id, col); err != nil {
				return fmt.Errorf("stamp demo tenant: %w", err)
			}
		}
	}
	for _, m := range cfg.Modules {
		for _, mig := range m.Migrations {
			if mig.Run != nil {
				if err := mig.Run(ctx, rt); err != nil {
					return fmt.Errorf("module %q migration %q: %w", m.Name, mig.Name, err)
				}
			}
		}
	}
	if err := seedInstallRoles(ctx, rt); err != nil {
		return err
	}
	return nil
}

// Open opens stores, seeds demo data when dev+demo are enabled, runs migrations,
// mounts modules, configures tenancy, and builds the panel.
func Open(ctx context.Context, cfg Config) (*Runtime, error) {
	rt, err := OpenStores(ctx, cfg)
	if err != nil {
		return nil, err
	}
	dev := cfg.devMode()
	if cfg.demoMode() {
		for _, m := range cfg.Modules {
			if m.SeedDemo != nil {
				if err := m.SeedDemo(ctx, rt.Svc); err != nil {
					_ = rt.Close()
					return nil, fmt.Errorf("module %q seed demo: %w", m.Name, err)
				}
			}
		}
	}

	if cfg.demoMode() {
		if tenants, err := LoadTenantsFile(cfg.dataDir()); err != nil {
			_ = rt.Close()
			return nil, err
		} else if id := columnTenantID(tenants); id != "" {
			col := "tenant_id"
			if tenants != nil && strings.TrimSpace(tenants.Column) != "" {
				col = strings.TrimSpace(tenants.Column)
			}
			if err := stampDemoColumnTenant(ctx, rt, id, col); err != nil {
				_ = rt.Close()
				return nil, fmt.Errorf("stamp demo tenant: %w", err)
			}
		}
	}
	for _, m := range cfg.Modules {
		for _, mig := range m.Migrations {
			if mig.Run != nil {
				if err := mig.Run(ctx, rt); err != nil {
					_ = rt.Close()
					return nil, fmt.Errorf("module %q migration %q: %w", m.Name, mig.Name, err)
				}
			}
		}
	}
	for _, m := range cfg.Modules {
		if m.Mount != nil {
			if err := m.Mount(ctx, rt.Svc); err != nil {
				_ = rt.Close()
				return nil, fmt.Errorf("module %q mount: %w", m.Name, err)
			}
		}
	}
	if err := mount.CheckMounts(ctx, rt.Svc); err != nil {
		_ = rt.Close()
		return nil, err
	}
	rt.Svc.RequireMounts()

	social, err := loadSocialAuth(rt.DataDir, dev)
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	limits, err := cfg.bodyLimits()
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	if _, err := ResolveSnapshotExportWait(cfg.SnapshotExportWait); err != nil {
		_ = rt.Close()
		return nil, err
	}
	deadlines, err := ResolveBodyDeadlines(BodyDeadlines{
		RequestBodyIdleTimeout:    cfg.RequestBodyIdleTimeout,
		RequestBodyWindow:         cfg.RequestBodyWindow,
		RequestBodyMinBytes:       cfg.RequestBodyMinBytes,
		SnapshotImportIdleTimeout: cfg.SnapshotImportIdleTimeout,
		SnapshotImportWindow:      cfg.SnapshotImportWindow,
		SnapshotImportMinBytes:    cfg.SnapshotImportMinBytes,
	})
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	pcfg := panel.Config{
		BodyDeadlines:      deadlines,
		MaxRequestBytes:    limits.MaxRequestBytes,
		MaxSnapshotBytes:   limits.MaxSnapshotBytes,
		MaxSnapshotImports: limits.MaxSnapshotImports,
		Social:             social,
		Path:               cfg.panelPath(),
		Brand:              cfg.brand(),
		Dev:                dev,
		UI:                 cfg.UI,
		DataDir:            rt.DataDir,
		Version:            cfg.version(),
		Media:              rt.Media,
		Users:              rt.Users,
		Tokens:             rt.Tokens,
		OpsHolders: func(ctx context.Context) (int, error) {
			users, err := rt.opsUsers(ctx)
			return len(users), err
		},
		IdleTimeout: cfg.IdleTimeout,
	}

	tenantScoped := mergedTenantScoped(cfg.Modules)
	tenantPath := tenantsPath(cfg.dataDir())
	initialTenantFile, initialTenantErr := os.Stat(tenantPath)
	tp, err := resolveTenancyProvider(cfg)
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	if tp != nil {
		var ten *panel.Tenancy
		var err error
		if fileCfg, ok := tp.(*TenantsConfig); ok && cfg.Tenancy == nil {
			r, live, e := newTenantsReloader(ctx, tenantPath, initialTenantFile, fileCfg, tenantScoped)
			ten, err = live, e
			if e == nil {
				r.missing = initialTenantErr != nil
				rt.tenants = r
			}
		} else {
			ten, err = tp.Tenancy(ctx, tenantScoped)
		}
		if err != nil {
			_ = rt.Close()
			return nil, err
		}
		pcfg.Tenancy = ten
	} else if cfg.demoMode() {
		var demoTenants []panel.Tenant
		for _, m := range cfg.Modules {
			if m.DemoTenants != nil {
				demoTenants = append(demoTenants, m.DemoTenants()...)
			}
		}
		if len(demoTenants) > 0 {
			pcfg.Tenancy = &panel.Tenancy{
				Label:        "Workspace",
				TenantScoped: tenantScoped,
				All: func(_ context.Context) []panel.Tenant {
					return append([]panel.Tenant(nil), demoTenants...)
				},
				Of: func(_ context.Context, _ meta.Session) []panel.Tenant {
					return demoTenants
				},
			}
		}
	}
	if rt.SQLStore != nil {
		pcfg.IndexLister = rt.SQLStore.ListIndexes
	}

	rt.Panel = panel.New(rt.Svc, rt.Meta, pcfg)
	if err := rt.Panel.InitError(); err != nil {
		_ = rt.Close()
		return nil, err
	}
	for _, m := range cfg.Modules {
		if m.ErasureHook != nil {
			rt.Panel.AddErasureHook(m.ErasureHook(rt))
		}
		if m.RestoreHook != nil {
			rt.Panel.AddRestoreHook(m.RestoreHook(rt))
		}
		for _, r := range m.Routes {
			pattern := strings.ToUpper(strings.TrimSpace(r.Method)) + " " + rt.Panel.Path() + r.Path
			rt.Panel.HandleAPI(m.Name, pattern, r.Handler)
		}
		for _, pg := range m.Pages {
			rt.Panel.AddPage(pg)
		}
		for _, d := range m.Dashboards {
			rt.Panel.AddDashboard(d)
		}
		for _, ca := range m.CustomActions {
			rt.Panel.AddAction(ca)
		}
		for _, fp := range m.FieldPolicies {
			rt.Panel.AddFieldPolicy(fp)
		}
		for _, fp := range m.FieldPresentations {
			rt.Panel.AddFieldPresentation(fp)
		}
		for _, sd := range m.Settings {
			rt.Panel.AddSetting(sd)
		}
		for _, pl := range m.Plugins {
			rt.Panel.RegisterPlugin(pl)
		}
		if m.RegisterPanel != nil {
			if err := m.RegisterPanel(rt); err != nil {
				_ = rt.Close()
				return nil, fmt.Errorf("module %q register panel: %w", m.Name, err)
			}
		}
	}

	if err := rt.migrateUploads(ctx); err != nil {
		_ = rt.Close()
		return nil, err
	}
	if err := rt.migrateAuthOpsIfNeeded(ctx); err != nil {
		_ = rt.Close()
		return nil, err
	}
	if err := rt.Panel.SeedRoles(ctx); err != nil {
		_ = rt.Close()
		return nil, err
	}
	if rt.tenants != nil {
		rt.close = append([]func() error{rt.tenants.listenReloadSignal()}, rt.close...)
	}
	return rt, nil
}

func (rt *Runtime) migrateUploads(ctx context.Context) error {
	legacy := storage.Dir{Root: rt.DataDir}
	res, err := rt.Panel.MigrateFileUploads(ctx, func(ctx context.Context, digest string) ([]byte, error) {
		return legacy.Get(ctx, "uploads/"+digest)
	})
	if err != nil {
		return fmt.Errorf("migrate uploads: %w", err)
	}
	for _, s := range res.Skipped {
		slog.Warn("Legacy upload not migrated: file missing or digest mismatch", "upload", s)
	}
	if res.Rows > 0 && res.Migrated != res.Rows {
		slog.Warn("Legacy uploads migrated partially", "rows", res.Rows, "migrated", res.Migrated)
	}
	return nil
}

// Handler mounts rt.Panel on a Laravel Go application for HTTP tests or embedding.
func (rt *Runtime) Handler() (http.Handler, error) {
	if rt.httpHandler != nil {
		return rt.httpHandler, nil
	}
	if rt.auth == nil {
		return nil, fmt.Errorf("auth store is not open")
	}
	appKey, err := ensureAppKey(rt.DataDir)
	if err != nil {
		return nil, err
	}
	opts := laravel.Options{
		Drivers: []db.Driver{sqlite.Driver, postgres.Driver},
		Users:   []laravel.UserProvider{laravel.Users[fgauth.User](rt.Users)},
		Mailers: map[string]mail.Transport{
			"log": &fileMailTransport{path: rt.Config.mailLogPath()},
		},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.App.Key = appKey
			cfg.App.URL = rt.Config.appURL()
			cfg.Database.Default = ""
			cfg.Database.URL = rt.auth.dsn
			cfg.Session.Driver = "database"
			cfg.Session.Table = "sessions"
			cfg.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, sessionCfg *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Global = panel.WithStreamingUploads(m.Global)
			m.Web = panel.WithConcurrentSessions(m.Web, sessionCfg.Session.Encrypt)
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{})
		},
		Routes: laravel.Routes{
			Web: func(r *routing.Router, _ *config.Config) {
				panel.Mount(r, rt.Panel)
				r.Get("/", func(req *web.Request) *web.Response { return web.Redirect(rt.Panel.Path() + "/") })
			},
		},
	}
	if rt.Panel != nil {
		registerSocial(&opts, rt.Panel.Social())
	}
	a, err := laravel.New(opts)
	if err != nil {
		return nil, err
	}
	rt.close = append([]func() error{a.Close}, rt.close...)
	rt.httpHandler = mapPausedWrites(a)
	return rt.httpHandler, nil
}

// Options builds a Laravel Go application from cfg, ready for laravel.Run(appkit.Options(cfg)).
// Startup failures are returned by NewOptions. laravel.Run cannot receive that error
// from this signature, so Options reports it on stderr and exits with status 1.
func Options(cfg Config) laravel.Options {
	opts, err := NewOptions(processContext(), cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cfg.appName(), err)
		os.Exit(1)
	}
	return opts
}

// NewOptions builds Laravel Go options and returns configuration or startup errors
// instead of panicking. ctx is the process context used to open stores and start jobs.
func NewOptions(ctx context.Context, cfg Config) (laravel.Options, error) {
	if ctx == nil {
		ctx = processContext()
	}
	// One process per installation (ADR-0007): serve-type commands take the
	// single-instance lock before anything opens the databases.
	lockForCommand(ctx, cfg, os.Args[1:])
	if !testing.Testing() {
		applyMemoryLimit()
	}
	if err := ValidateModules(cfg.Modules); err != nil {
		return laravel.Options{}, err
	}
	dataDir := cfg.dataDir()
	authDB, err := openAuthStore(ctx, dataDir, cfg.authDSN(), cfg.devMode())
	if err != nil {
		return laravel.Options{}, err
	}
	appKey, err := ensureAppKey(dataDir)
	if err != nil {
		_ = authDB.Close()
		return laravel.Options{}, err
	}
	social, err := loadStartupSocialAuth(ctx, dataDir, cfg.metaDSN(), cfg.devMode())
	if err != nil {
		_ = authDB.Close()
		return laravel.Options{}, err
	}
	if social.Enabled() {
		probe := config.Social{}
		if err := social.ApplyBuiltin(&probe); err != nil {
			_ = authDB.Close()
			return laravel.Options{}, err
		}
	}
	cmds := []laravel.Command{
		&makeUserCmd{cfg: cfg},
		&installCmd{cfg: cfg},
		&backupCmd{cfg: cfg},
		&disasterBackupCmd{cfg: cfg},
		&disasterRestoreCmd{cfg: cfg},
		&resetSessionsCmd{cfg: cfg},
		&opsListCmd{cfg: cfg},
		&revokeRoleCmd{cfg: cfg},
	}
	cmds = append(cmds, cfg.ExtraCommands...)

	var (
		opened  *Runtime
		openErr error
	)
	opts := laravel.Options{
		Drivers: []db.Driver{sqlite.Driver, postgres.Driver},
		Users:   []laravel.UserProvider{laravel.Users[fgauth.User](authDB.users)},
		Mailers: map[string]mail.Transport{
			"log": &fileMailTransport{path: cfg.mailLogPath()},
		},
		Configure: func(lcfg *config.Config, _ *config.Env) {
			lcfg.App.Key = appKey
			lcfg.App.URL = cfg.appURL()
			lcfg.Database.Default = ""
			lcfg.Database.URL = authDB.dsn
			lcfg.Session.Driver = "database"
			lcfg.Session.Table = "sessions"
			lcfg.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, sessionCfg *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Global = panel.WithStreamingUploads(m.Global)
			m.Web = panel.WithConcurrentSessions(m.Web, sessionCfg.Session.Encrypt)
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{})
		},
		Register: func(_ *laravel.Registrar) error {
			rt, err := Open(ctx, cfg)
			if err != nil {
				openErr = err
				return err
			}
			if err := rt.StartJobs(ctx); err != nil {
				_ = rt.Close()
				openErr = err
				return err
			}
			if serveTypeCommands[commandName(os.Args[1:])] {
				rt.warnMultipleOps(ctx, slog.Default())
			}
			opened = rt
			return nil
		},
		Routes: laravel.Routes{
			Web: func(r *routing.Router, _ *config.Config) {
				if opened == nil || openErr != nil {
					return
				}
				panel.Mount(r, opened.Panel)
				r.Get("/", func(req *web.Request) *web.Response { return web.Redirect(opened.Panel.Path() + "/") })
			},
		},
		Commands: cmds,
	}
	registerSocial(&opts, social)
	return opts, nil
}

// seedInstallRoles seeds the default built-in roles (ops, admin, editor, viewer) on a
// fresh installation and records the ops role migration as applied so subsequent
// org-scoped --role admin accounts are not promoted to ops.
func seedInstallRoles(ctx context.Context, rt *Runtime) error {
	if rt == nil || rt.Meta == nil {
		return nil
	}
	roles, err := rt.Meta.Roles(ctx)
	if err != nil || len(roles) > 0 {
		return err
	}
	for _, r := range []meta.Role{
		{Name: panel.RoleOps, Label: "Platform Operator", Grants: map[string][]string{"*": {"*"}}},
		{Name: panel.RoleAdmin, Label: "Admin", Grants: map[string][]string{"*": {"*"}}},
		{Name: "editor", Label: "Editor", Grants: map[string][]string{"*": {"read", "create", "update", "delete", "restore", "export"}}},
		{Name: "viewer", Label: "Viewer", Grants: map[string][]string{"*": {"read", "export"}}},
	} {
		if err := rt.Meta.PutRole(ctx, r); err != nil {
			return err
		}
	}
	return rt.Meta.MarkMigration(ctx, meta.OpsRoleMigration)
}

// migrateAuthOpsIfNeeded upgrades auth.db users on an existing installation before
// Panel.SeedRoles marks meta.OpsRoleMigration as applied.
func (rt *Runtime) migrateAuthOpsIfNeeded(ctx context.Context) error {
	if rt == nil || rt.Meta == nil || rt.auth == nil {
		return nil
	}
	roles, err := rt.Meta.Roles(ctx)
	if err != nil || len(roles) == 0 {
		return err
	}
	done, err := rt.Meta.HasMigration(ctx, meta.OpsRoleMigration)
	if err != nil || done {
		return err
	}
	return rt.auth.migrateAuthUsersOps(ctx)
}
