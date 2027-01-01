package panel

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	fgauth "github.com/fastygo/auth"
	authconfig "github.com/fastygo/auth/config"
	"go.laravel.com/auth/social"

	"github.com/fastygo/core/meta"
)

// socialUnion is the startup snapshot of static and tenant social providers.
type socialUnion struct {
	// defaults are the static providers a tenant without a saved config uses.
	defaults []authconfig.SocialProvider
	// additional are tenant-only providers, registered separately so a tenant
	// provider with missing credentials does not stop the application.
	additional []authconfig.SocialProvider
	static     *fgauth.SocialProviders
	callbacks  []socialCallback
	log        *slog.Logger
	dev        bool
}

type socialCallback struct {
	path     string
	provider string
	tenant   bool
}

func isCustomSocial(p authconfig.SocialProvider) bool {
	if p.Kind != "" {
		return p.Kind == "oidc"
	}
	return p.Name != "google" && p.Name != "github" && p.Name != "microsoft"
}

func socialCallbackPath(p authconfig.SocialProvider) string {
	if p.RedirectURL == "" {
		return "/auth/" + p.Name + "/callback"
	}
	u, err := url.Parse(p.RedirectURL)
	if err != nil {
		return ""
	}
	return u.Path
}

func defaultSocialCallbackPath(p authconfig.SocialProvider) bool {
	path := socialCallbackPath(p)
	return path == "/auth/"+p.Name+"/callback"
}

func (s *SocialAuth) defaultProviders() []authconfig.SocialProvider {
	if !s.Enabled() {
		return nil
	}
	if s.union != nil {
		return s.union.defaults
	}
	return s.config.Social.Providers
}

// TenantSocialAuth returns a copy of static (which may be nil) combined with
// the providers saved by every tenant in the auth constructor. Hosts pass its
// Register and ApplyBuiltin methods to the Laravel Go application at startup,
// or use Panel.Social after building the panel. Static providers take
// precedence; tenant providers follow in tenant ID order. If two custom OIDC
// providers share a name but use different endpoints, only the first is
// registered. Pass dev as true only in development or tests to allow HTTP
// endpoints on loopback addresses; otherwise OIDC endpoints must use HTTPS.
func TenantSocialAuth(ctx context.Context, static *SocialAuth, m *meta.Store, dev ...bool) (*SocialAuth, error) {
	return tenantSocialAuth(ctx, static, m, slog.Default(), len(dev) > 0 && dev[0])
}

func tenantSocialAuth(ctx context.Context, static *SocialAuth, m *meta.Store, log *slog.Logger, dev bool) (*SocialAuth, error) {
	if static != nil && static.union != nil && static.union.dev == dev {
		return static, nil
	}
	var env func(string) string
	u := &socialUnion{log: log, dev: dev}
	var providers []authconfig.SocialProvider
	if static != nil {
		env = static.env
		if static.union != nil {
			// Rebuild the union when the panel runs in a different mode.
			u.defaults = slices.Clone(static.union.defaults)
			u.static = static.union.static
			providers = slices.Clone(static.union.defaults)
		} else {
			u.defaults = slices.Clone(static.config.Social.Providers)
			u.static = static.providers
			providers = slices.Clone(static.config.Social.Providers)
		}
	}
	if !dev {
		kept := filterTenantSocial(providers, false)
		if len(kept) != len(providers) {
			log.Warn("static social providers using HTTP are disabled outside development")
			built, err := fgauth.BuildSocialProviders(kept, env)
			if err != nil {
				return nil, err
			}
			providers = kept
			u.defaults = slices.Clone(kept)
			u.static = built
		}
	}
	for _, p := range providers {
		u.addCallback(p, false)
	}
	var saved []meta.TenantSetting
	if m != nil {
		var err error
		saved, err = m.TenantSettings(ctx, authConstructorKey)
		if err != nil {
			return nil, err
		}
	}
	for _, row := range saved {
		cfg, err := loadStoredAuthConfig([]byte(row.Value))
		if err != nil {
			log.Error("skip invalid tenant auth configuration", "tenant", row.TenantID, "error", err)
			continue
		}
		for i, p := range cfg.Social.Providers {
			if err := loopbackHTTPError(p, i, dev); err != nil {
				log.Warn("skip tenant social provider that violates the security policy", "tenant", row.TenantID, "provider", p.Name, "field", err.Field)
				continue
			}
			u.addCallback(p, true)
			i := slices.IndexFunc(providers, func(q authconfig.SocialProvider) bool { return q.Name == p.Name })
			if i < 0 {
				providers = append(providers, p)
				u.additional = append(u.additional, p)
				continue
			}
			if isCustomSocial(p) && !sameCustomSocial(providers[i], p) {
				log.Warn("custom OIDC provider conflicts with another provider of the same name; use a distinct name", "tenant", row.TenantID, "provider", p.Name)
				continue
			}
			// A compatible tenant provider may have credentials while the
			// tenant-only provider chosen first does not.
			if j := slices.IndexFunc(u.additional, func(q authconfig.SocialProvider) bool { return q.Name == p.Name }); j >= 0 {
				if !socialCredentialsSet(providers[i], env) && socialCredentialsSet(p, env) {
					providers[i] = p
					u.additional[j] = p
				}
			}
		}
	}
	built, err := fgauth.BuildSocialProviders(providers, env)
	if err != nil {
		return nil, err
	}
	out := &SocialAuth{providers: built, env: env, union: u}
	if static != nil {
		out.config = static.config
	} else {
		out.config = authconfig.Defaults()
	}
	out.config.Social.Providers = providers
	return out, nil
}

func socialCredentialsSet(p authconfig.SocialProvider, env func(string) string) bool {
	one, err := fgauth.BuildSocialProviders([]authconfig.SocialProvider{p}, env)
	if err != nil {
		return false
	}
	_, err = one.Options(social.Provider(p.Name))
	return err == nil
}

func sameCustomSocial(a, b authconfig.SocialProvider) bool {
	scopes := func(p authconfig.SocialProvider) []string {
		if len(p.Scopes) == 0 {
			return []string{"openid", "email", "profile"}
		}
		return p.Scopes
	}
	return isCustomSocial(a) && isCustomSocial(b) && a.Name == b.Name &&
		a.AuthorizeURL == b.AuthorizeURL && a.TokenURL == b.TokenURL &&
		a.UserinfoURL == b.UserinfoURL && a.Issuer == b.Issuer &&
		slices.Equal(scopes(a), scopes(b))
}

func (u *socialUnion) addCallback(p authconfig.SocialProvider, tenant bool) {
	path := socialCallbackPath(p)
	if path == "" || defaultSocialCallbackPath(p) {
		return
	}
	for _, c := range u.callbacks {
		if c.path == path {
			if c.provider != p.Name {
				u.log.Warn("social callback path is used by different providers; mount one path per provider", "path", path, "provider", p.Name)
			}
			return
		}
	}
	u.callbacks = append(u.callbacks, socialCallback{path: path, provider: p.Name, tenant: tenant})
}

// socialRestartRequired lists providers whose configuration needs a restart
// before Laravel Go registers their custom OIDC endpoints or callback path.
func (p *Panel) socialRestartRequired(cfg authconfig.Config) []string {
	out := []string{}
	s := p.Social()
	for _, sp := range cfg.Social.Providers {
		restart := false
		if isCustomSocial(sp) {
			restart = true
			if s != nil {
				for _, registered := range s.config.Social.Providers {
					if sameCustomSocial(registered, sp) {
						restart = false
						break
					}
				}
			}
		}
		path := socialCallbackPath(sp)
		if path != "" && !defaultSocialCallbackPath(sp) && path != p.cfg.Path+"/api/auth/social/"+sp.Name+"/callback" {
			mounted := false
			if s != nil && s.union != nil {
				for _, cb := range s.union.callbacks {
					if cb.path == path && cb.provider == sp.Name {
						mounted = true
						break
					}
				}
			}
			if !mounted {
				restart = true
			}
		}
		if restart {
			out = append(out, sp.Name)
		}
	}
	return out
}

// defaultSocialCallback serves the framework's default callback path
// /auth/{provider}/callback for any provider, including providers added to a
// tenant after startup.
func (p *Panel) defaultSocialCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/auth/")
		name, ok := strings.CutSuffix(rest, "/callback")
		if !ok || name == "" || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		p.authHandlers.SocialCallbackFor(name).ServeHTTP(w, r)
	})
}

// validateTenantSocialCallbacks rejects constructor callback paths that would
// replace panel API routes. Unchanged static paths remain valid.
func (p *Panel) validateTenantSocialCallbacks(cfg authconfig.Config) error {
	base := p.cfg.Path
	for i, sp := range cfg.Social.Providers {
		path := socialCallbackPath(sp)
		if path == base+"/api/auth/social/"+sp.Name+"/callback" {
			continue
		}
		if path != "/" && path != base+"/api" && !strings.HasPrefix(path, base+"/api/") {
			continue
		}
		static := false
		for _, q := range p.cfg.Social.defaultProviders() {
			if q.Name == sp.Name && socialCallbackPath(q) == path {
				static = true
				break
			}
		}
		if !static {
			return fmt.Errorf("social.providers[%d].redirectUrl uses a reserved path; leave it empty or use %s/api/auth/social/%s/callback", i, base, sp.Name)
		}
	}
	return nil
}
