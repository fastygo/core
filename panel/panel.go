// Package panel serves the Adminity admin API and the embedded Svelte panel.
//
// It is a layer over fastygo/server's CoreService and the domain modules mounted on its datasets:
// every read and write goes through the core with the signed-in person's principal, so dataset RBAC and
// PII rules of the core still apply.
package panel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/httpapi"
	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"

	fgauth "github.com/fastygo/auth"
	lgauth "go.laravel.com/auth"

	"github.com/fastygo/auth/handlers"

	"github.com/fastygo/core/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
	"github.com/fastygo/core/storage"
)

// Config configures the panel.
type Config struct {
	// Path is where the panel lives, "/admin" by default.
	Path string
	// Brand is the name in the sidebar.
	Brand string
	// Dev turns on development mode: the test login admin / admin@123 and demo helpers.
	Dev bool
	// Users is the Entity v3 user provider from github.com/fastygo/auth.
	Users *fgauth.Users
	// Social configures the default social sign-in providers from auth.config.json.
	// Tenants can also save their own providers in the auth constructor.
	Social *SocialAuth
	// Tokens is the Entity v3 API token guard from github.com/fastygo/auth.
	Tokens *fgauth.TokenGuard
	// Redirect is an optional OIDC redirect provider (such as Authfly).
	Redirect auth.RedirectProvider
	// SessionCookie overrides the session cookie name documented in OpenAPI (default "laravel_session").
	SessionCookie string
	// UI is the built Svelte app (index.html at its root).
	UI fs.FS
	// DataDir holds backup files; empty keeps backups in memory only.
	DataDir string
	// Backups stores backup files. When nil, files go to DataDir/backups, or to memory if DataDir is empty.
	Backups storage.Blobs
	// BackupRetentionDays deletes backups older than this many days when positive. 0 disables age-based deletion.
	BackupRetentionDays int
	// BackupRetentionCount keeps at most this many newest backups per tenant when positive.
	// Zero or negative defaults to 7.
	BackupRetentionCount int
	// Media stores upload bytes in fastygo/server's content-addressed blob store (ADR-0002).
	Media ports.MediaStore
	// MediaDataset is the dataset holding media metadata records. Default "panel-media".
	MediaDataset string
	// MaxUploadBytes limits one upload. Default 25 MB.
	MaxUploadBytes int64
	// MaxUploadsPerMin limits uploads per user per minute. Default 60.
	MaxUploadsPerMin int
	// MaxUploadBytesPerDay limits total uploaded bytes per user per 24h. Default 500 MiB.
	MaxUploadBytesPerDay int64
	// BlobDeleter removes unreferenced blobs during garbage collection. Default: Config.Media when it implements DeleteBlob.
	BlobDeleter BlobDeleter
	// Datasets limits the panel to these datasets; empty means every dataset.
	Datasets []string
	// Tenancy enables multi-tenancy (workspace switching and strict isolation).
	Tenancy *Tenancy
	// Plugins enabled by name; nil enables every built-in plugin.
	Plugins []string
	// IndexLister optionally lists all indexes stored for a dataset, including explicitly declared ones.
	IndexLister func(ctx context.Context, dataset string) ([]domain.IndexSpec, error)
	// ExternalPlugins registers additional host plugins.
	ExternalPlugins []ExternalPlugin
	// Logger receives panel warnings and errors (also copied to the log viewer).
	Logger *slog.Logger
	// Version is shown by the health plugin.
	Version string
	// IdleTimeout ends a session after this period without requests. Default 30m.
	IdleTimeout time.Duration
	// MaxRequestBytes limits request bodies of the panel API, module routes and
	// the MCP endpoint. Zero uses DefaultMaxRequestBytes (1 MiB).
	MaxRequestBytes int64
	// MaxSnapshotBytes limits CSV imports. Zero uses DefaultMaxSnapshotBytes (256 MiB).
	MaxSnapshotBytes int64
	// MaxSnapshotImports limits concurrent CSV imports. Zero uses DefaultMaxSnapshotImports (1).
	// A negative value is rejected when the panel starts.
	MaxSnapshotImports int
	// BodyDeadlines sets the progress deadlines for streamed request bodies.
	BodyDeadlines BodyDeadlines
	// ConfirmTTL sets how long password re-confirmation remains valid. Default 15m.
	ConfirmTTL time.Duration
	// RemoteBackups optionally mirrors created backups to remote object storage.
	RemoteBackups BackupStorage
	// CacheCheck optionally verifies cache health in GET /api/plugins/health.
	CacheCheck func(ctx context.Context) error
	// OpsHolders optionally counts platform operators for the ops-only health plugin.
	OpsHolders func(ctx context.Context) (int, error)
	// Account optionally handles self-service password/email changes requiring current password.
	Account auth.AccountProvider
}

// Panel is the HTTP handler of the admin panel.
type Panel struct {
	cfg     Config
	svc     *service.CoreService
	meta    *meta.Store
	mux     *http.ServeMux
	started time.Time
	log     *slog.Logger

	mu              sync.Mutex
	trashMu         sync.Mutex
	piiUnflag       *PIIUnflag
	extPlugins      map[string]ExternalPlugin
	aggregator      Aggregator
	storeAggregator StoreAggregator
	dashboards      []Dashboard
	pages           []CustomPage
	actions         []CustomAction
	tabs            []resourceTab
	logHTTP         bool
	httpTotal       atomic.Int64
	http5xx         atomic.Int64
	settings        []SettingDef

	initErr    error
	csvImports chan struct{}
	mcpOnce    sync.Once
	mcpServer  http.Handler
	mcpErr     error

	mediaMu    sync.Mutex
	mediaReady bool

	erasureHooks []ErasureHook

	tenantFieldsMu    sync.Mutex
	tenantFieldsDone  map[string]string
	tenantDefaultDone bool
	restoreHooks      []func(context.Context) error

	runningJobs    map[string]QueueJob
	delayedJobs    map[string]QueueJob
	dismissedDead  map[string]bool
	schedulerRuns  []ScheduledRun
	backupSchedule string
	locales        []LocaleDef
	themes         []ThemeDef
	banners        []Banner
	usedPlugins    []string

	policies       []FieldPolicy
	recordPolicies []recordPolicyEntry
	privateFields  map[string]bool
	presentations  []FieldPresentation

	uploadMu    sync.Mutex
	uploadHits  map[string][]time.Time
	uploadDaily map[string][]uploadByteEntry

	apiRoutes      []apiRoute
	platformRoutes map[string]string

	authHandlers  *handlers.Handlers
	startupSocial *SocialAuth
	authConfigs   authConfigCache
}

const defaultSessionCookie = "laravel_session"

func (p *Panel) sessionCookieName() string {
	if p.cfg.SessionCookie != "" {
		return p.cfg.SessionCookie
	}
	return defaultSessionCookie
}

// New builds the panel handler.
func New(svc *service.CoreService, m *meta.Store, cfg Config) *Panel {
	if cfg.Path == "" {
		cfg.Path = "/admin"
	}
	cfg.Path = "/" + strings.Trim(cfg.Path, "/")
	if cfg.Brand == "" {
		cfg.Brand = "Adminity"
	}
	logHTTP := cfg.Logger != nil
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Backups == nil {
		if cfg.DataDir != "" {
			cfg.Backups = storage.Dir{Root: cfg.DataDir}
		} else {
			cfg.Backups = storage.NewMemory()
		}
	}
	p := &Panel{cfg: cfg, svc: svc, meta: m, mux: http.NewServeMux(), started: time.Now(), logHTTP: logHTTP, log: slog.New(logTee{Handler: cfg.Logger.Handler(), meta: m}), extPlugins: map[string]ExternalPlugin{}}
	p.initLimits()
	for _, ep := range cfg.ExternalPlugins {
		p.RegisterPlugin(ep)
	}
	if p.svc != nil && p.cfg.Tenancy != nil && p.cfg.Tenancy.Column != "" {
		ds, err := p.svc.ListDatasets(context.Background(), domain.OfflinePrincipal{})
		if err == nil {
			for _, d := range ds {
				if err := p.checkGlobalUniqueness(d); err != nil {
					panic(err)
				}
			}
		}
	}
	merged, err := tenantSocialAuth(context.Background(), p.cfg.Social, p.meta, p.log, p.cfg.Dev)
	if err != nil {
		p.log.Error("load tenant social providers", "error", err)
		merged = p.cfg.Social
		if merged != nil && merged.dev && !p.cfg.Dev {
			// Do not fall back to providers built for development.
			merged = nil
			p.cfg.Social = nil
		}
	}
	p.startupSocial = merged
	p.authHandlers = p.newAuthHandlers()
	p.routes()
	return p
}

// Path returns the panel path.
func (p *Panel) Path() string { return p.cfg.Path }

func (p *Panel) api(pattern string, h func(w http.ResponseWriter, r *http.Request, s meta.Session)) {
	if !p.routeRecorded(pattern) {
		p.recordRoute(pattern, true, "")
	}
	p.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		s, ok := p.session(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		if s.RoleLookupErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "Could not resolve the current user role.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			token := r.Header.Get("X-CSRF-Token")
			if token == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
				var openErr error
				if bodyState(r) != nil {
					openErr = p.openBody(w, r, p.requestBodyOptions(min(p.maxRequestBytes(), int64(1<<20))))
				} else {
					r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				}
				if openErr == nil {
					if err := r.ParseForm(); err == nil {
						token = r.PostForm.Get("csrf")
					}
				}
			}
			if token == "" && r.URL.Path == p.cfg.Path+"/api/tenant" && isTenantForm(r) {
				r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
				if err := r.ParseForm(); err == nil {
					token = r.PostForm.Get("csrf")
				}
			}
			if token != s.CSRF {
				writeErr(w, http.StatusForbidden, "csrf", "Missing or invalid CSRF token.")
				return
			}
		}
		// A page still displaying the previous tenant reads that tenant, subject to membership checks.
		if r.Method == http.MethodGet && p.cfg.Tenancy != nil && r.URL.Path != p.cfg.Path+"/api/meta" {
			if expected := r.Header.Get("X-Adminity-Tenant"); expected != "" {
				if _, pinned := r.Context().Value(askedTenantKey{}).(string); !pinned {
					r = InTenant(r, expected)
				}
			}
		}
		ctx, status, code, msg := p.resolveTenant(r, s)
		if status != 0 {
			writeErr(w, status, code, msg)
			return
		}
		r = r.WithContext(ctx)
		if !p.checkExpectedTenant(w, r, pattern) {
			return
		}
		if !p.sensitiveRoute(w, r, s, pattern) {
			return
		}
		lw := &statusWriter{ResponseWriter: w, req: r}
		h(lw, r, s)
		if lw.status >= 500 {
			_ = p.meta.WriteLog(context.WithoutCancel(ctx), activeTenantID(ctx), "error", r.Method+" "+r.URL.Path+" failed", map[string]any{"status": lw.status})
		}
	})
}

// statusWriter records the response status so server errors reach the log viewer.
type statusWriter struct {
	http.ResponseWriter
	status int
	req    *http.Request
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// writerRequest returns the request that w answers, when w was wrapped by api().
func writerRequest(w http.ResponseWriter) *http.Request {
	for w != nil {
		if sw, ok := w.(*statusWriter); ok {
			return sw.req
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
	return nil
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (p *Panel) routes() {
	base := p.cfg.Path
	m := p.mux
	for _, rt := range []string{
		"POST " + base + "/api/auth/login",
		"POST " + base + "/api/auth/logout",
		"GET " + base + "/api/auth/me",
		"GET " + base + "/api/auth/options",
		"POST " + base + "/api/auth/two-factor-challenge",
		"POST " + base + "/api/auth/forgot-password",
		"POST " + base + "/api/auth/reset-password",
	} {
		p.recordRoute(rt, false, "")
	}
	p.registerSocialRoutes(base)
	m.HandleFunc("POST "+base+"/api/auth/login", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.Login() }))
	m.HandleFunc("POST "+base+"/api/auth/logout", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.Logout() }))
	m.HandleFunc("GET "+base+"/api/auth/me", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.Me() }))
	m.HandleFunc("GET "+base+"/api/auth/options", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.AuthOptions() }))
	m.HandleFunc("POST "+base+"/api/auth/two-factor-challenge", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.TwoFactorChallenge() }))
	m.HandleFunc("POST "+base+"/api/auth/forgot-password", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.ForgotPassword() }))
	m.HandleFunc("POST "+base+"/api/auth/reset-password", p.authRoute(func(h *handlers.Handlers) http.Handler { return h.ResetPassword() }))

	p.api("GET "+base+"/api/openapi.json", p.handleOpenAPI)
	p.api("GET "+base+"/api/contract", p.handleContract)
	p.api("GET "+base+"/api/auth/confirm", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.ConfirmStatus() }))
	p.api("POST "+base+"/api/auth/confirm", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.ConfirmPassword() }))
	p.api("GET "+base+"/api/meta", p.handleMeta)
	p.api("POST "+base+"/api/tenant", p.handleSwitchTenant)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/records", p.handleList)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/records", p.handleCreate)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/records/{id}", p.handleGet)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/records/{id}/history", p.handleHistory)
	p.api("PATCH "+base+"/api/resources/{dataset}/{collection}/records/{id}", p.handlePatch)
	p.api("DELETE "+base+"/api/resources/{dataset}/{collection}/records/{id}", p.handleDelete)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/bulk", p.handleBulk)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/export.csv", p.handleExport)
	p.api("POST "+base+"/api/markdown/preview", p.handleMarkdownPreview)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/export.xlsx", p.handleExportXLSX)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/export.json", p.handleExportJSON)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/import.csv", p.handleImportCSV)
	p.api("GET "+base+"/api/views", p.handleViewsList)
	p.api("POST "+base+"/api/views", p.handleViewCreate)
	p.api("DELETE "+base+"/api/views/{id}", p.handleViewDelete)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/options", p.handleOptions)
	p.api("GET "+base+"/api/search", p.handleSearch)
	p.api("GET "+base+"/api/dashboard", p.handleDashboard)
	p.api("GET "+base+"/api/dashboards", p.handleDashboards)
	p.api("POST "+base+"/api/dashboards", p.handleDashboardCreate)
	p.api("PATCH "+base+"/api/dashboards/{id}", p.handleDashboardUpdate)
	p.api("DELETE "+base+"/api/dashboards/{id}", p.handleDashboardDelete)
	p.api("GET "+base+"/api/dashboards/{id}/widgets/{widget}", p.handleDashboardWidget)
	p.api("GET "+base+"/api/pages", p.handlePagesList)
	p.api("GET "+base+"/api/pages/{slug}", p.handlePageGet)
	p.api("GET "+base+"/api/pages/{slug}/widgets/{widget}", p.handlePageWidget)
	p.api("POST "+base+"/api/pages/{slug}/submit", p.handlePageSubmit)
	p.api("GET "+base+"/api/resources/{dataset}/{collection}/aggregate", p.handleAggregate)
	p.api("GET "+base+"/api/activity", p.handleActivity)
	p.api("GET "+base+"/api/uploads", p.handleUploadsList)
	p.api("POST "+base+"/api/uploads", p.handleUpload)
	p.api("GET "+base+"/api/uploads/{digest}", p.handleUploadGet)
	p.api("DELETE "+base+"/api/uploads/{digest}", p.handleUploadDelete)
	p.api("GET "+base+"/api/notifications", p.handleNotificationsList)
	p.api("POST "+base+"/api/notifications/{id}/read", p.handleNotificationRead)
	p.api("POST "+base+"/api/notifications/read-all", p.handleNotificationReadAll)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/actions/{name}", p.handleResourceAction)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/records/{id}/actions/{name}", p.handleRowAction)
	p.api("POST "+base+"/api/resources/{dataset}/{collection}/bulk-actions/{name}", p.handleBulkAction)
	p.api("GET "+base+"/api/pii/unflag", p.handlePIIUnflagGet)
	p.api("POST "+base+"/api/pii/unflag", p.handlePIIUnflagPost)
	p.api("GET "+base+"/api/settings", p.handleSettingsGet)
	p.api("PATCH "+base+"/api/settings", p.handleSettingsPatch)
	p.api("GET "+base+"/api/profile", p.handleProfileGet)
	p.api("PATCH "+base+"/api/profile", p.handleProfilePatch)
	p.api("POST "+base+"/api/profile/password", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.ProfilePassword() }))
	p.api("POST "+base+"/api/profile/email", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.ProfileEmail() }))
	p.api("POST "+base+"/api/profile/two-factor/enable", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.TwoFactorEnable() }))
	p.api("POST "+base+"/api/profile/two-factor/confirm", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.TwoFactorConfirm() }))
	p.api("POST "+base+"/api/profile/two-factor/disable", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.TwoFactorDisable() }))
	p.api("POST "+base+"/api/profile/two-factor/recovery-codes", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.TwoFactorRecoveryCodes() }))
	p.api("POST "+base+"/api/plugins/mcp/call", p.handleMCPCall)
	p.api("GET "+base+"/api/plugins/ext/{name}", p.handleExtPlugin)
	p.api("POST "+base+"/api/plugins/ext/{name}", p.handleExtPlugin)
	p.registerAdminRoutes(base)
	p.registerAuthConstructorRoutes(base)
	p.registerPluginRoutes(base)

	m.HandleFunc(base, p.serveUI)
	m.HandleFunc(base+"/", p.serveUI)
}

// Handler returns the panel with security headers applied to every response.
func (p *Panel) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := randomToken(16)
		ctx := context.WithValue(r.Context(), nonceKey{}, nonce)
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		start := time.Now()
		sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if ReadDeadlineProbe != nil {
			ReadDeadlineProbe(sr)
		}
		p.limitRequestBody(p.mux).ServeHTTP(sr, r.WithContext(ctx))
		if sr.body != nil && sr.body.failure != nil && !sr.wrote {
			sr.intercept(http.StatusOK)
		}
		p.httpTotal.Add(1)
		if sr.status >= 500 {
			p.http5xx.Add(1)
			p.log.Warn("http.request", "method", r.Method, "path", r.URL.Path, "status", sr.status, "duration_ms", time.Since(start).Milliseconds())
		} else if p.logHTTP {
			p.log.Info("http.request", "method", r.Method, "path", r.URL.Path, "status", sr.status, "duration_ms", time.Since(start).Milliseconds())
		}
	})
}

// HTTPStats returns total handled HTTP requests and 5xx responses observed by Handler.
func (p *Panel) HTTPStats() (total int64, errors5xx int64) {
	return p.httpTotal.Load(), p.http5xx.Load()
}

type statusRecorder struct {
	http.ResponseWriter
	status     int
	body       *streamedBody
	wrote      bool
	suppressed bool
}

// intercept replaces a handler's response with the body error when reading the
// request body failed, including when the handler ignored that error.
func (s *statusRecorder) intercept(code int) bool {
	if s.wrote {
		return s.suppressed
	}
	s.wrote = true
	if s.body == nil || s.body.failure == nil {
		return false
	}
	var maxErr *http.MaxBytesError
	if code == http.StatusRequestEntityTooLarge && errors.As(s.body.failure, &maxErr) {
		// The handler already wrote a specific size-limit response.
		return false
	}
	s.suppressed = true
	rec := &bodyErrorWriter{target: s.ResponseWriter}
	writeBodyFailure(rec, s.body.failure)
	s.status = rec.status
	return true
}

type bodyErrorWriter struct {
	target http.ResponseWriter
	status int
}

func (b *bodyErrorWriter) Header() http.Header         { return b.target.Header() }
func (b *bodyErrorWriter) WriteHeader(code int)        { b.status = code; b.target.WriteHeader(code) }
func (b *bodyErrorWriter) Write(p []byte) (int, error) { return b.target.Write(p) }

func (s *statusRecorder) WriteHeader(code int) {
	if s.intercept(code) {
		return
	}
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	if s.intercept(http.StatusOK) {
		return len(p), nil
	}
	return s.ResponseWriter.Write(p)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

type nonceKey struct{}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// coreErr maps core errors to HTTP responses. A request the client canceled gets 499 with no body,
// and an expired deadline gets 504, as classified by fastygo/server (ADR-0031); neither is a server error.
func coreErr(w http.ResponseWriter, err error) {
	if writeCanceled(w, writerRequest(w), err) {
		return
	}
	switch {
	case errors.Is(err, meta.ErrLastOperator):
		writeErr(w, http.StatusConflict, "last_operator", meta.ErrLastOperator.Error())
	case errors.Is(err, domain.ErrNotFound) || errors.Is(err, meta.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		writeErr(w, http.StatusNotFound, "not_found", "Not found.")
	case errors.Is(err, domain.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation", strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": "))
	case errors.Is(err, domain.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "conflict", "This record was changed by someone else. Reload it and try again.")
	case errors.Is(err, domain.ErrTenantUnconfigured):
		writeErr(w, http.StatusForbidden, "tenant_unconfigured", "This collection has no tenant configuration.")
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrUnauthorized):
		writeErr(w, http.StatusForbidden, "forbidden", "You may not do that.")
	case errors.Is(err, domain.ErrWritePaused):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "write_paused", "Writes are temporarily paused.")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func decode(r *http.Request, v any) error {
	return decodeOptional(r, v, false)
}

func decodeOptional(r *http.Request, v any, allowEmpty bool) error {
	if b := bodyState(r); b != nil {
		_, err := decodeBody(b.w, r, v, allowEmpty, 0)
		return err
	}
	// Buffered auth routes: the body is capped by limitRequestBody.
	return json.NewDecoder(r.Body).Decode(v)
}

// logFailure logs err at error level, or at debug level when the client canceled the request or its deadline passed.
func (p *Panel) logFailure(ctx context.Context, msg string, err error) {
	switch httpapi.ClassifyError(ctx, err) {
	case httpapi.StatusClientClosedRequest, http.StatusGatewayTimeout:
		p.log.Debug(msg, "error", err)
	default:
		p.log.Error(msg, "error", err)
	}
}

// writeCanceled writes 499 through fastygo/server or 504 when the request was canceled or ran out of time,
// and reports whether it did. Domain errors keep the panel's own error format.
func writeCanceled(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if r == nil {
		r = (&http.Request{Method: http.MethodGet}).WithContext(context.Background())
	}
	switch httpapi.ClassifyError(r.Context(), err) {
	case httpapi.StatusClientClosedRequest:
		httpapi.WriteError(w, r, err)
		return true
	case http.StatusGatewayTimeout:
		writeErr(w, http.StatusGatewayTimeout, "gateway_timeout", "The request took too long.")
		return true
	}
	return false
}

// internalErr writes a 500 for err, unless the request was canceled or timed out.
func internalErr(w http.ResponseWriter, r *http.Request, err error) {
	if writeCanceled(w, r, err) {
		return
	}
	writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

// Principal builds a real dataset-scoped core principal for the signed-in session.
// Dataset access is narrowed to Config.Datasets and the active tenant's Datasets;
// PII access requires the role to hold the "pii" (or "*") grant.
func (p *Panel) Principal(ctx context.Context, s meta.Session) domain.Principal {
	return p.bindTenant(ctx, p.sessionPrincipal(ctx, s))
}

func (p *Panel) sessionPrincipal(ctx context.Context, s meta.Session) domain.Principal {
	id := s.UserID
	if id == "" {
		id = s.Username
	}
	if id == "" {
		id = "panel"
	}
	role := domain.RoleRead
	pii := false
	if IsOrgAdmin(s.Role) {
		role = domain.RoleAdmin
		pii = true
	} else {
		for _, rName := range meta.SplitRoles(s.Role) {
			if r, ok := p.role(ctx, rName); ok {
				for _, ops := range r.Grants {
					for _, op := range ops {
						switch op {
						case "*":
							role = domain.RoleWrite
							pii = true
						case "pii":
							pii = true
						case "create", "update", "delete", "restore", "forceDelete":
							if role == domain.RoleRead {
								role = domain.RoleWrite
							}
						}
					}
				}
			}
		}
	}
	if scopes, ok := mcpScopesOf(ctx); ok {
		pii = pii && contains(scopes, "pii.read")
		if !contains(scopes, "records.write") {
			role = domain.RoleRead
		} else if role == domain.RoleAdmin {
			role = domain.RoleWrite
		}
	}
	datasets := p.allowedDatasets(ctx)
	if datasets != nil && len(datasets) == 0 {
		return domain.NewTokenPrincipal(id)
	}
	var grants []domain.Grant
	if datasets == nil {
		grants = []domain.Grant{{Dataset: domain.AllDatasets, Role: role, PII: pii}}
	} else {
		grants = make([]domain.Grant, 0, len(datasets))
		for _, ds := range datasets {
			grants = append(grants, domain.Grant{Dataset: ds, Role: role, PII: pii})
		}
	}
	sp, err := domain.NewScopedPrincipal(id, grants...)
	if err != nil {
		return domain.NewTokenPrincipal(id)
	}
	return sp
}

// allowedDatasets returns the effective dataset list for ctx, or nil when unrestricted.
func (p *Panel) allowedDatasets(ctx context.Context) []string {
	var base []string
	if len(p.cfg.Datasets) > 0 {
		base = append(base, p.cfg.Datasets...)
	}
	if sc := tenantOf(ctx); sc != nil && len(sc.current.Datasets) > 0 {
		if base == nil {
			base = append([]string{}, sc.current.Datasets...)
		} else {
			inter := []string{}
			for _, d := range sc.current.Datasets {
				if contains(base, d) {
					inter = append(inter, d)
				}
			}
			base = inter
		}
	}
	return base
}

func (p *Panel) sessionFromContext(ctx context.Context) (meta.Session, bool) {
	sess := fgauth.Session(ctx)
	if sess == nil {
		return meta.Session{}, false
	}
	u := lgauth.User[fgauth.User](ctx)
	if u == nil {
		return meta.Session{}, false
	}
	username := u.Name
	if username == "" {
		username = u.Email
	}
	name := username
	if customName, ok := sess.Value[string]("panel.name"); ok && customName != "" {
		name = customName
	}
	role := u.Role
	imp, _ := sess.Value[string]("panel.impersonator")
	if imp != "" {
		if impUser, ok := sess.Value[string]("panel.impersonate_user"); ok && impUser != "" {
			username = impUser
			name = impUser
		}
		if impRole, ok := sess.Value[string]("panel.impersonate_role"); ok && impRole != "" {
			role = impRole
		}
	}
	var roleLookupErr error
	if assigned, err := p.meta.UserRole(ctx, username); err == nil && assigned != "" {
		role = assigned
	} else if err != nil && !errors.Is(err, meta.ErrNotFound) {
		// Do not fall back to the authentication store's potentially stale role.
		role = "viewer"
		roleLookupErr = err
	}
	if imp != "" {
		actor := u.Name
		if actor == "" {
			actor = u.Email
		}
		actorRole := u.Role
		assigned, err := p.meta.UserRole(ctx, actor)
		if err == nil && assigned != "" {
			actorRole = assigned
		} else if err != nil && !errors.Is(err, meta.ErrNotFound) {
			return meta.Session{}, false
		}
		// The actor must still be allowed to impersonate the target.
		var actorTenants []string
		if !IsOps(actorRole) && p.cfg.Tenancy != nil && p.cfg.Tenancy.Of != nil {
			for _, t := range p.cfg.Tenancy.Of(ctx, meta.Session{UserID: u.ID, Username: actor, Email: u.Email, Role: actorRole}) {
				actorTenants = append(actorTenants, t.ID)
			}
		}
		allowed := p.impersonationDenied(ctx, actorRole, username, role, actorTenants) == ""
		if !allowed {
			for _, k := range []string{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role", "panel.tenant"} {
				sess.Forget(k)
			}
			username = actor
			name = actor
			role = actorRole
			imp = ""
		}
	}
	tenantID, _ := sess.Value[string]("panel.tenant")
	csrf := sess.Token()
	if csrf == "" {
		csrf = randomToken(24)
		sess.Put("_token", csrf)
	}
	return meta.Session{
		TokenHash:        sess.ID(),
		UserID:           u.ID,
		Username:         username,
		Email:            u.Email,
		Name:             name,
		Role:             role,
		Provider:         u.Provider,
		Impersonator:     imp,
		TenantID:         tenantID,
		CSRF:             csrf,
		TwoFactorEnabled: u.TwoFactorCredentials() != nil,
		RoleLookupErr:    roleLookupErr,
	}, true
}

// session returns the signed-in panel session. The idle timeout is enforced
// earlier by handlers.IdleMiddleware, attached in Mount.
func (p *Panel) session(r *http.Request) (meta.Session, bool) {
	ctx := r.Context()
	if fgauth.Session(ctx) == nil {
		return meta.Session{}, false
	}
	u := lgauth.User[fgauth.User](ctx)
	if u == nil {
		return meta.Session{}, false
	}
	return p.sessionFromContext(ctx)
}

func (p *Panel) me(ctx context.Context, s meta.Session) map[string]any {
	out := map[string]any{
		"user":         map[string]string{"id": s.UserID, "username": s.Username, "name": s.Name, "role": s.Role},
		"csrf":         s.CSRF,
		"impersonator": s.Impersonator,
		"can":          p.grantsFor(ctx, s.Role),
	}
	if tp := p.tenancyPayload(ctx); tp != nil {
		out["tenancy"] = tp
	}
	locs, locMsgs := p.localeList()
	out["locales"] = locs
	if len(locMsgs) > 0 {
		out["localeMessages"] = locMsgs
	}
	p.mu.Lock()
	if len(p.themes) > 0 {
		out["themes"] = append([]ThemeDef(nil), p.themes...)
	}
	if len(p.banners) > 0 {
		out["banners"] = append([]Banner(nil), p.banners...)
	}
	p.mu.Unlock()
	return out
}

// resources lists every resource the panel knows, derived from dataset schemas.
func (p *Panel) resources(ctx context.Context) ([]schema.Resource, error) {
	if p.svc == nil {
		return nil, nil
	}
	if p.cfg.Tenancy != nil && p.cfg.Tenancy.Column != "" && tenantOf(ctx) != nil {
		p.syncTenantCollections(ctx)
	}
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		return nil, err
	}
	var out []schema.Resource
	for _, d := range ds {
		if !p.datasetAllowed(ctx, d.ID) {
			continue
		}
		if len(d.EntityModel) == 0 {
			continue
		}
		rs, err := schema.Resources(d.ID, d.EntityModel)
		if err != nil {
			return nil, err
		}
		for _, res := range rs {
			out = append(out, p.applyResourceActions(ctx, p.applyPrivateFields(p.applyPresentationMetadata(p.applyFieldPresentations(p.applyFieldPolicies(p.resourceTenantField(ctx, res)))))))
		}
	}
	return out, nil
}

func (p *Panel) Resource(ctx context.Context, dataset, collection string) (schema.Resource, error) {
	rs, err := p.resources(ctx)
	if err != nil {
		return schema.Resource{}, err
	}
	for _, r := range rs {
		if r.Dataset == dataset && r.Collection == collection {
			if err := p.CheckTenantCollection(ctx, dataset, collection); err != nil {
				return schema.Resource{}, err
			}
			return r, nil
		}
	}
	if p.strictTenant(ctx) && p.datasetAllowed(ctx, dataset) {
		if err := domain.CheckTenantCollection(p.tenantScopedContext(ctx), dataset, collection); err != nil {
			return schema.Resource{}, err
		}
	}
	return schema.Resource{}, fmt.Errorf("%w: unknown resource", domain.ErrNotFound)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (p *Panel) handleMeta(w http.ResponseWriter, r *http.Request, s meta.Session) {
	rs, err := p.resources(r.Context())
	if err != nil {
		coreErr(w, err)
		return
	}
	visible := p.visibleResources(r.Context(), s, rs)
	counts, _ := p.meta.TrashCounts(r.Context(), activeTenantID(r.Context()))
	resp := map[string]any{
		"brand":              p.cfg.Brand,
		"path":               p.cfg.Path,
		"dev":                p.cfg.Dev,
		"resources":          visible,
		"plugins":            p.pluginList(r.Context(), s),
		"trash":              counts,
		"me":                 p.me(r.Context(), s),
		"timezone":           p.profileTimezone(r.Context(), s),
		"idleTimeoutSeconds": int(p.idleTimeout(r.Context()).Seconds()),
	}
	if tp := p.tenancyPayload(r.Context()); tp != nil {
		resp["tenancy"] = tp
	}
	locs, locMsgs := p.localeList()
	resp["locales"] = locs
	if len(locMsgs) > 0 {
		resp["localeMessages"] = locMsgs
	}
	p.mu.Lock()
	if len(p.themes) > 0 {
		resp["themes"] = append([]ThemeDef(nil), p.themes...)
	}
	if len(p.banners) > 0 {
		resp["banners"] = append([]Banner(nil), p.banners...)
	}
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (p *Panel) serveUI(w http.ResponseWriter, r *http.Request) {
	if p.cfg.UI == nil {
		http.Error(w, "The panel UI is not built. Run: cd web && bun run build", http.StatusServiceUnavailable)
		return
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, p.cfg.Path), "/")
	if rel != "" && rel != "index.html" {
		if f, err := p.cfg.UI.Open(rel); err == nil {
			f.Close()
			if strings.HasPrefix(rel, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, p.cfg.UI, rel)
			return
		}
		if strings.HasPrefix(rel, "assets/") || path.Ext(rel) != "" {
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(p.cfg.UI, "index.html")
	if err != nil {
		http.Error(w, "The panel UI is not built.", http.StatusServiceUnavailable)
		return
	}
	nonce, _ := r.Context().Value(nonceKey{}).(string)
	page := strings.ReplaceAll(string(index), "__CSP_NONCE__", nonce)
	// A <base> makes the relative asset URLs resolve under the panel path for both /admin and /admin/.
	page = strings.Replace(page, "<head>", `<head><base href="`+p.cfg.Path+`/">`, 1)
	page = p.stampPreferences(page, r)
	if fallback := p.tenantFallback(r); fallback != "" {
		marker := "<div id=\"app\"></div>"
		page = strings.Replace(page, marker, marker+"<noscript>"+fallback+"</noscript>", 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

// stampPreferences writes the theme, skin, density and locale saved in cookies onto <html>, so the
// Svelte shell paints the saved appearance before any script runs and keeps it when JavaScript is disabled.
func cookieOr(r *http.Request, name, fallback string) string {
	if c, err := r.Cookie(name); err == nil && c.Value != "" {
		return c.Value
	}
	return fallback
}

func (p *Panel) stampPreferences(page string, r *http.Request) string {
	pick := func(name, fallback string, allowed ...string) string {
		v := cookieOr(r, name, fallback)
		for _, a := range allowed {
			if v == a {
				return v
			}
		}
		return fallback
	}
	theme := pick("adminity.theme", "system", "system", "light", "dark")
	skin := pick("adminity.skin", "sky", "sky", "minimal", "grafite")
	density := pick("adminity.density", "comfortable", "comfortable", "compact")
	lang := strings.ToLower(cookieOr(r, "adminity.locale", "en"))
	if !p.isAllowedLocale(lang) {
		lang = "en"
	}
	dir := ""
	locs, _ := p.localeList()
	for _, l := range locs {
		if l.Code == lang && l.Dir == "rtl" {
			dir = ` dir="rtl"`
		}
	}
	attrs := "<html lang=\"" + lang + "\"" + dir + "\" data-theme=\"" + theme + "\" data-skin=\"" + skin + "\" data-density=\"" + density + "\""
	if theme == "dark" {
		attrs = "<html class=\"dark\" lang=\"" + lang + "\"" + dir + "\" data-theme=\"dark\" data-skin=\"" + skin + "\" data-density=\"" + density + "\""
	}
	return strings.Replace(page, "<html lang=\"en\"", attrs, 1)
}
