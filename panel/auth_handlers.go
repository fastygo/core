package panel

// The panel's JSON authentication endpoints are served by
// github.com/fastygo/auth/handlers. This file wires the panel-specific
// behavior (me payload, tenant and impersonation cleanup, confirmation
// actor, audit log, account providers) into those handlers through hooks.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	fgauth "github.com/fastygo/auth"
	authconfig "github.com/fastygo/auth/config"
	"github.com/fastygo/auth/handlers"
	"go.laravel.com/session"

	"github.com/fastygo/core/auth"
	"github.com/fastygo/core/meta"
)

// errSocialNoTenant marks a social sign-in whose user belongs to no workspace.
var errSocialNoTenant = errors.New("social sign-in user has no workspace")

// defaultRuntimeAuthConfig is the single source of the auth.config.json a
// tenant uses until the auth constructor saves one, for both the runtime and
// the constructor (GET, preview, export and zip). AdminitY enables remember-me, two-factor
// authentication and password reset, leaves email verification off, ends idle
// sessions after 30 minutes and keeps password confirmation valid for 15
// minutes. Social providers come from the loaded auth.config.json, but linking
// by verified email stays off, as before.
func (p *Panel) defaultRuntimeAuthConfig() authconfig.Config {
	cfg := authconfig.Defaults()
	cfg.Remember.Enabled = true
	cfg.TwoFactor.Enabled = true
	cfg.PasswordReset.Enabled = true
	cfg.EmailVerification.Enabled = false
	cfg.IdleTimeout.Minutes = int(defaultIdleTimeout / time.Minute)
	cfg.PasswordConfirmation.WithinMinutes = int(defaultConfirmTTL / time.Minute)
	if p.cfg.Social.Enabled() {
		cfg.Social.Providers = p.cfg.Social.defaultProviders()
	}
	cfg.Social.LinkByVerifiedEmail = false
	return cfg
}

// authConfigCache holds each tenant's runtime auth configuration until the
// auth constructor saves a new one for that tenant.
type authConfigCache struct {
	mu      sync.Mutex
	tenants map[string]authconfig.Config
}

// tenantAuthConfig returns the tenant's saved constructor config, or the
// AdminitY default when the tenant has not saved one.
func (p *Panel) tenantAuthConfig(ctx context.Context, tenant string) (authconfig.Config, error) {
	c := &p.authConfigs
	c.mu.Lock()
	defer c.mu.Unlock()
	if cfg, ok := c.tenants[tenant]; ok {
		return cfg, nil
	}
	cfg := p.defaultRuntimeAuthConfig()
	saved, err := p.meta.AppSettings(ctx, tenant)
	if err != nil {
		return authconfig.Config{}, err
	}
	if raw, ok := saved[authConstructorKey]; ok {
		if cfg, err = loadStoredAuthConfig([]byte(raw), authConfigOptions(p.cfg.Dev)); err != nil {
			return authconfig.Config{}, err
		}
	}
	if c.tenants == nil {
		c.tenants = map[string]authconfig.Config{}
	}
	c.tenants[tenant] = cfg
	return cfg, nil
}

// forgetTenantAuthConfig drops the cached runtime config of tenant after the
// constructor saves it.
func (p *Panel) forgetTenantAuthConfig(tenant string) {
	p.authConfigs.mu.Lock()
	delete(p.authConfigs.tenants, tenant)
	p.authConfigs.mu.Unlock()
}

// authConfigTenant returns the tenant whose auth configuration applies to r.
// Authenticated panel routes carry the resolved tenant. Other requests use the
// signed-in session's tenant, then the tenant stored in the session (for
// example during a two-factor challenge), and otherwise the default tenant.
func (p *Panel) authConfigTenant(r *http.Request) string {
	if tenantOf(r.Context()) != nil {
		return activeTenantID(r.Context())
	}
	if s, ok := p.sessionFromContext(r.Context()); ok {
		if ctx, status, _, _ := p.resolveTenant(r, s); status == 0 {
			return activeTenantID(ctx)
		}
	}
	if sess := fgauth.Session(r.Context()); sess != nil {
		if id, ok := sess.Value[string]("panel.tenant"); ok && id != "" {
			return id
		}
	}
	return meta.DefaultTenant
}

// authConfigFor implements handlers.Hooks.ConfigFor.
func (p *Panel) authConfigFor(r *http.Request) (authconfig.Config, error) {
	return p.tenantAuthConfig(r.Context(), p.authConfigTenant(r))
}

func (p *Panel) newAuthHandlers() *handlers.Handlers {
	var social *fgauth.SocialProviders
	if p.startupSocial != nil {
		social = p.startupSocial.providers
	}
	hooks := handlers.Hooks{
		Dev:               p.cfg.Dev,
		AllowLoopbackHTTP: p.cfg.Dev,
		Redirect:          p.cfg.Redirect != nil,
		ConfigFor:         p.authConfigFor,
		// Several tenants share one Host, so bind social callbacks to the
		// same tenant that selects the request configuration.
		TenantFor: func(r *http.Request) (string, error) {
			return p.authConfigTenant(r), nil
		},
		// Explicit panel configuration (and the test setters) overrides the
		// tenant configuration; otherwise the tenant configuration wins.
		IdleTimeout: p.cfg.IdleTimeout,
		ConfirmTTL:  p.cfg.ConfirmTTL,
		AfterLogin:  p.afterLogin,
		BuildMe:     p.buildMe,
		ActorUsername: func(ctx context.Context, _ *session.Session, _ *fgauth.User) string {
			if s, ok := p.sessionFromContext(ctx); ok {
				return meta.SecurityOwner(s)
			}
			return ""
		},
		IsImpersonating: func(ctx context.Context, _ *session.Session, _ *fgauth.User) bool {
			s, ok := p.sessionFromContext(ctx)
			return ok && s.Impersonator != ""
		},
		Audit: func(ctx context.Context, ev handlers.AuditEvent) {
			_ = p.meta.WriteLog(ctx, activeTenantID(ctx), ev.Level, ev.Message, ev.Fields)
		},
		LogError: func(msg string, err error) {
			p.log.Error(msg, "error", err)
		},
		AfterEmailChange: func(ctx context.Context, u *fgauth.User, email string) {
			username := u.Name
			if username == "" {
				username = u.Email
			}
			if s, ok := p.sessionFromContext(ctx); ok {
				username = s.Username
			}
			if prof, err := p.meta.GetProfile(ctx, username); err == nil {
				prof.Email = email
				_ = p.meta.PutProfile(ctx, prof)
			}
		},
	}
	if p.startupSocial != nil && p.startupSocial.env != nil {
		hooks.SocialEnv = p.startupSocial.env
	}
	// Password changes use Laravel Go directly unless a custom account provider applies.
	if !(p.cfg.Account == nil && p.cfg.Users != nil) {
		hooks.ChangePassword = p.changePassword
	}
	if p.accountProvider() != nil || p.cfg.Users == nil {
		hooks.ChangeEmail = p.changeEmail
	}
	return handlers.New(p.cfg.Users, p.defaultRuntimeAuthConfig(), social, p.cfg.Path, hooks)
}

func (p *Panel) changePassword(ctx context.Context, _ *fgauth.User, current, next string) error {
	ap := p.accountProvider()
	if ap == nil {
		return &handlers.HTTPError{Status: http.StatusNotImplemented, Code: "auth_provider_unsupported", Message: "Password changes are managed by your identity provider."}
	}
	s, _ := p.sessionFromContext(ctx)
	if err := ap.ChangePassword(ctx, s.Username, current, next); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return handlers.ErrInvalidCredentials
		}
		return err
	}
	return nil
}

func (p *Panel) changeEmail(ctx context.Context, _ *fgauth.User, current, email string) error {
	ap := p.accountProvider()
	if ap == nil {
		return &handlers.HTTPError{Status: http.StatusNotImplemented, Code: "auth_provider_unsupported", Message: "Email changes are managed by your identity provider."}
	}
	s, _ := p.sessionFromContext(ctx)
	if err := ap.ChangeEmail(ctx, s.Username, current, email); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return handlers.ErrInvalidCredentials
		}
		return err
	}
	return nil
}

// afterLogin clears impersonation state and resolves the tenant, as the panel
// login, two-factor challenge and social callback did.
func (p *Panel) afterLogin(r *http.Request, sess *session.Session, _ *fgauth.User) (context.Context, error) {
	social := strings.Contains(r.URL.Path, "/callback")
	keys := []string{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role", "panel.name"}
	if social {
		keys = append(keys, "panel.tenant")
	}
	sess.Forget(keys...)
	s, ok := p.sessionFromContext(r.Context())
	if !ok {
		return r.Context(), nil
	}
	ctx, status, code, msg := p.resolveTenant(r, s)
	if status != 0 {
		if social {
			return ctx, &handlers.HTTPError{Status: http.StatusForbidden, Code: "social_no_tenant", Message: "You do not belong to any workspace."}
		}
		return ctx, &handlers.HTTPError{Status: status, Code: code, Message: msg}
	}
	return ctx, nil
}

func (p *Panel) buildMe(r *http.Request, _ *session.Session, _ *fgauth.User) (map[string]any, error) {
	s, ok := p.sessionFromContext(r.Context())
	if !ok {
		return nil, &handlers.HTTPError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "Sign in to continue."}
	}
	ctx := r.Context()
	if tenantOf(ctx) == nil {
		var status int
		var code, msg string
		ctx, status, code, msg = p.resolveTenant(r, s)
		if status != 0 {
			return nil, &handlers.HTTPError{Status: status, Code: code, Message: msg}
		}
	}
	return p.me(ctx, s), nil
}

// authPick selects one fastygo/auth handler. It is resolved per request so a
// rebuilt handler set (after the idle timeout or confirmation TTL changes) is used.
type authPick func(*handlers.Handlers) http.Handler

// authRoute serves one fastygo/auth handler.
func (p *Panel) authRoute(pick authPick) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { pick(p.authHandlers).ServeHTTP(w, r) }
}

// authAPI serves one authenticated fastygo/auth handler behind the panel's
// session, CSRF and tenant checks.
func (p *Panel) authAPI(pick authPick) func(http.ResponseWriter, *http.Request, meta.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ meta.Session) { pick(p.authHandlers).ServeHTTP(w, r) }
}

func (p *Panel) socialCallbackHandler(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ReadDeadlineProbe != nil {
			ReadDeadlineProbe(w)
		}
		p.authHandlers.SocialCallbackFor(name).ServeHTTP(w, r)
	})
}

// Social returns the social sign-in providers registered at startup: the static
// providers plus those saved by tenants in the auth constructor.
func (p *Panel) Social() *SocialAuth { return p.startupSocial }

func (p *Panel) registerSocialRoutes(base string) {
	m := p.mux
	for _, rt := range []struct {
		pattern string
		h       authPick
	}{
		{"GET " + base + "/api/auth/social/{provider}/redirect", func(h *handlers.Handlers) http.Handler { return h.SocialRedirect() }},
		{"GET " + base + "/api/auth/social/{provider}/callback", func(h *handlers.Handlers) http.Handler { return h.SocialCallback() }},
	} {
		p.recordRoute(rt.pattern, false, "")
		m.Handle(rt.pattern, p.authRoute(rt.h))
	}
	p.api("GET "+base+"/api/profile/social", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.SocialStatus() }))
	p.api("POST "+base+"/api/profile/social/{provider}/connect", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.SocialConnect() }))
	p.api("POST "+base+"/api/profile/social/disconnect", p.authAPI(func(h *handlers.Handlers) http.Handler { return h.SocialDisconnect() }))
}
