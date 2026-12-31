package panel

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	fgauth "github.com/fastygo/auth"
	authconfig "github.com/fastygo/auth/config"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/config"
	"go.laravel.com/web"

	"github.com/fastygo/core/meta"
)

// SocialProviderInfo is the public description of a configured sign-in provider.
type SocialProviderInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// SocialAuth holds the providers built from auth.config.json. Credentials are
// read only from the environment variable names in that file.
type SocialAuth struct {
	providers *fgauth.SocialProviders
	config    authconfig.Config
}

// NewSocialAuth builds configured providers. Credentials are read later, when
// the Laravel Go application starts.
func NewSocialAuth(cfg authconfig.Config, env func(string) string) (*SocialAuth, error) {
	cfg.Social.Providers = slices.Clone(cfg.Social.Providers)
	p, err := fgauth.BuildSocialProviders(cfg.Social.Providers, env)
	if err != nil {
		return nil, err
	}
	return &SocialAuth{providers: p, config: cfg}, nil
}

// LoadSocialAuth loads an auth.config.json file.
func LoadSocialAuth(path string, env func(string) string) (*SocialAuth, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read auth config: %w", err)
	}
	s, err := parseSocialAuth(data, env)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func parseSocialAuth(data []byte, env func(string) string) (*SocialAuth, error) {
	cfg, err := authconfig.Load(data)
	if err != nil {
		return nil, err
	}
	return NewSocialAuth(cfg, env)
}

// Enabled reports whether any social provider is configured.
func (s *SocialAuth) Enabled() bool {
	return s != nil && s.providers != nil && len(s.config.Social.Providers) > 0
}

func providerLabel(name string) string {
	switch name {
	case "google":
		return "Google"
	case "github":
		return "GitHub"
	case "microsoft":
		return "Microsoft"
	case "authfly":
		return "Authfly"
	}
	r := []rune(strings.ReplaceAll(strings.ReplaceAll(name, "-", " "), "_", " "))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

func (s *SocialAuth) list() []SocialProviderInfo {
	out := []SocialProviderInfo{}
	if s.Enabled() {
		for _, p := range s.config.Social.Providers {
			out = append(out, SocialProviderInfo{Name: p.Name, Label: providerLabel(p.Name)})
		}
	}
	return out
}

func (s *SocialAuth) has(name string) bool {
	if s.Enabled() {
		for _, p := range s.config.Social.Providers {
			if p.Name == name {
				return true
			}
		}
	}
	return false
}

// Register adds the custom OAuth2 providers to the Laravel Go application.
func (s *SocialAuth) Register(r *laravel.Registrar) error {
	if !s.Enabled() {
		return nil
	}
	return s.providers.Register(r)
}

// ApplyBuiltin sets Google, GitHub and Microsoft clients on the framework configuration.
func (s *SocialAuth) ApplyBuiltin(target *config.Social) error {
	if !s.Enabled() {
		return nil
	}
	return s.providers.ApplyBuiltin(target)
}

// syncSocialConfirmation aligns the auth library's confirmation window with the panel's.
func (p *Panel) syncSocialConfirmation() {
	if p.cfg.Social.Enabled() && p.cfg.Users != nil && p.cfg.Users.PasswordConfirmationWithin == 0 {
		p.cfg.Users.PasswordConfirmationWithin = p.confirmTTL()
	}
}

type socialFailure struct {
	err     error
	code    string
	key     string
	status  int
	message string
}

var (
	errSocialImpersonation = errors.New("social account changes are disabled while impersonating")
	errSocialNoTenant      = errors.New("social sign-in user has no workspace")
	socialBcrypt           = regexp.MustCompile("^[$]2[aby][$][0-9]{2}[$][./A-Za-z0-9]{53}$")
)

var socialFailures = []socialFailure{
	{fgauth.ErrSocialDifferentProvider, "social_different_provider", "socialErrDifferentProvider", http.StatusConflict, "This account is linked to a different sign-in provider."},
	{fgauth.ErrSocialEmailTaken, "social_email_taken", "socialErrEmailTaken", http.StatusConflict, "An account already uses this email address. Sign in with your password and connect the provider in your profile."},
	{fgauth.ErrSocialEmailNotVerified, "social_email_not_verified", "socialErrEmailNotVerified", http.StatusForbidden, "The sign-in provider has not verified this email address."},
	{fgauth.ErrSocialProfile, "social_profile", "socialErrProfile", http.StatusBadGateway, "The sign-in provider returned an invalid profile."},
	{fgauth.ErrSocialEmailRequired, "social_email_required", "socialErrEmailRequired", http.StatusForbidden, "The sign-in provider returned no email address."},
	{fgauth.ErrSocialRegistrationDisabled, "social_registration_disabled", "socialErrRegistrationDisabled", http.StatusForbidden, "No account is connected to this sign-in. Ask an administrator for an account, then connect the provider in your profile."},
	{fgauth.ErrSocialAlreadyLinked, "social_already_linked", "socialErrAlreadyLinked", http.StatusConflict, "Your account is already connected to another provider identity. Disconnect it first."},
	{fgauth.ErrSocialIdentityInUse, "social_identity_in_use", "socialErrIdentityInUse", http.StatusConflict, "This provider identity is already connected to another account."},
	{fgauth.ErrSocialUnlinkNoPassword, "social_unlink_no_password", "socialErrUnlinkNoPassword", http.StatusConflict, "You cannot disconnect this provider because your account has no local password. Set a password first."},
	{fgauth.ErrSocialCallbackMode, "social_callback_mode", "socialErrCallbackMode", http.StatusForbidden, "This sign-in request does not match the one you started. Start again."},
	{fgauth.ErrPasswordNotConfirmed, "password_confirmation_required", "socialErrPasswordNotConfirmed", http.StatusForbidden, "Confirm your password to continue."},
	{fgauth.ErrNotAuthenticated, "social_unauthenticated", "socialErrNotAuthenticated", http.StatusUnauthorized, "Sign in to continue."},
	{fgauth.ErrNoSession, "social_no_session", "socialErrNoSession", http.StatusInternalServerError, "Your session is unavailable. Start again."},
	{social.ErrNotConfigured, "social_not_configured", "socialErrNotConfigured", http.StatusNotFound, "This sign-in provider is not configured."},
	{social.ErrDenied, "social_denied", "socialErrDenied", http.StatusForbidden, "Sign-in was cancelled at the provider."},
	{social.ErrInvalidState, "social_invalid_state", "socialErrInvalidState", http.StatusForbidden, "The sign-in request expired or is invalid. Start again."},
	{errSocialImpersonation, "social_impersonation", "socialErrImpersonation", http.StatusForbidden, "Connected accounts cannot be changed while impersonating another user."},
	{errSocialNoTenant, "social_no_tenant", "socialErrNoTenant", http.StatusForbidden, "You do not belong to any workspace."},
	{fgauth.ErrTwoFactorNotStored, "two_factor_not_stored", "socialErrTwoFactorNotStored", http.StatusInternalServerError, "Two-factor settings could not be saved. Try again."},
	{fgauth.ErrEmailVerificationNotStored, "email_verification_not_stored", "socialErrEmailVerificationNotStored", http.StatusInternalServerError, "Email verification could not be saved. Try again."},
	{fgauth.ErrDevSeedInProduction, "dev_seed_in_production", "socialErrDevSeedInProduction", http.StatusForbidden, "The development account cannot be created in production."},
	{fgauth.ErrTokenNotFound, "token_not_found", "socialErrTokenNotFound", http.StatusNotFound, "The API key was not found."},
}

var socialGenericFailure = socialFailure{nil, "social_failed", "socialErrFailed", http.StatusBadGateway, "The sign-in provider could not complete the request. Try again."}

func mapSocialError(err error) socialFailure {
	for _, f := range socialFailures {
		if errors.Is(err, f.err) {
			return f
		}
	}
	var se interface{ StatusCode() int }
	if errors.As(err, &se) && se.StatusCode() == http.StatusNotFound {
		for _, f := range socialFailures {
			if f.code == "social_not_configured" {
				return f
			}
		}
	}
	return socialGenericFailure
}

func writeSocialError(w http.ResponseWriter, err error) {
	f := mapSocialError(err)
	writeErr(w, f.status, f.code, f.message)
}

func (p *Panel) registerSocialRoutes(base string) {
	m := p.mux
	for _, r := range []struct {
		pattern string
		h       http.HandlerFunc
	}{
		{"GET " + base + "/api/auth/social/{provider}/redirect", p.handleSocialRedirect},
		{"GET " + base + "/api/auth/social/{provider}/callback", p.handleSocialCallback},
	} {
		p.recordRoute(r.pattern, false, "")
		m.HandleFunc(r.pattern, r.h)
	}
	p.api("GET "+base+"/api/profile/social", p.handleSocialStatus)
	p.api("POST "+base+"/api/profile/social/{provider}/connect", p.handleSocialConnect)
	p.api("POST "+base+"/api/profile/social/disconnect", p.handleSocialDisconnect)
}

func (p *Panel) socialRedirect(w http.ResponseWriter, r *http.Request, path string, query url.Values) {
	target := strings.TrimSuffix(p.Path(), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (p *Panel) socialRedirectError(w http.ResponseWriter, r *http.Request, link bool, err error) {
	f := mapSocialError(err)
	if f.status >= 500 {
		p.log.Error("social sign-in failed", "error", err)
	}
	page := "/login"
	if link {
		page = "/profile"
	}
	p.socialRedirect(w, r, page, url.Values{"socialError": {f.code}})
}

// finishSocialResponse runs the deferred hooks of a framework response, such as
// the one that sets the provider's Location header.
func finishSocialResponse(wr *web.Request, res *web.Response) (string, error) {
	if res == nil {
		return "", errors.New("auth: empty social redirect response")
	}
	if err := res.Cause(); err != nil {
		return "", err
	}
	done := web.Handler(func(*web.Request) *web.Response { return res }).Respond(wr)
	if err := done.Cause(); err != nil {
		return "", err
	}
	location := done.Header.Get("Location")
	u, err := url.Parse(location)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("auth: social provider did not return a redirect (status %d)", done.Status)
	}
	return location, nil
}

func (p *Panel) handleSocialRedirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	provider := r.PathValue("provider")
	wr := fgauth.WebRequest(r.Context())
	if !p.cfg.Social.has(provider) || p.cfg.Users == nil {
		p.socialRedirectError(w, r, false, social.ErrNotConfigured)
		return
	}
	if wr == nil || !wr.HasSession() {
		p.socialRedirectError(w, r, false, fgauth.ErrNoSession)
		return
	}
	if _, err := p.cfg.Social.providers.Options(social.Provider(provider)); err != nil {
		p.log.Error("social provider credentials", "provider", provider, "error", err)
		p.socialRedirectError(w, r, false, social.ErrNotConfigured)
		return
	}
	location, err := finishSocialResponse(wr, p.cfg.Social.providers.Redirect(wr, social.Provider(provider)))
	if err != nil {
		p.socialRedirectError(w, r, false, err)
		return
	}
	http.Redirect(w, r, location, http.StatusFound)
}

func linkedProvider(u *fgauth.User) string {
	if u == nil || u.Provider == "" || u.Provider == "local" {
		return ""
	}
	return u.Provider
}

func (p *Panel) handleSocialCallback(w http.ResponseWriter, r *http.Request) {
	p.finishSocialCallback(w, r, r.PathValue("provider"))
}

func (p *Panel) finishSocialCallback(w http.ResponseWriter, r *http.Request, name string) {
	w.Header().Set("Cache-Control", "no-store")
	wr := fgauth.WebRequest(r.Context())
	if !p.cfg.Social.has(name) || p.cfg.Users == nil {
		p.socialRedirectError(w, r, false, social.ErrNotConfigured)
		return
	}
	if wr == nil || !wr.HasSession() {
		p.socialRedirectError(w, r, false, fgauth.ErrNoSession)
		return
	}
	provider := social.Provider(name)
	link := fgauth.IsSocialLinkCallback(wr, provider)
	if link {
		s, ok := p.session(r)
		if !ok {
			p.socialRedirectError(w, r, false, fgauth.ErrNotAuthenticated)
			return
		}
		if s.Impersonator != "" {
			p.socialRedirectError(w, r, true, errSocialImpersonation)
			return
		}
		if _, ok, err := p.confirmation(r.Context(), s); err != nil || !ok {
			if err == nil {
				err = fgauth.ErrPasswordNotConfirmed
			}
			p.socialRedirectError(w, r, true, err)
			return
		}
	}
	// The panel never creates users and never links accounts by email.
	u, err := p.cfg.Users.SocialCallback(wr, p.cfg.Social.providers, provider, fgauth.SocialLoginOptions{
		DisableRegistration: true,
		LinkByVerifiedEmail: false,
	})
	if link {
		if err != nil {
			p.socialRedirectError(w, r, true, err)
			return
		}
		p.socialRedirect(w, r, "/profile", url.Values{"socialLinked": {"1"}})
		return
	}
	if errors.Is(err, lgauth.ErrTwoFactorRequired) {
		fgauth.ClearPasswordConfirmation(wr.Context())
		p.socialRedirect(w, r, "/two-factor-challenge", nil)
		return
	}
	if err != nil {
		p.socialRedirectError(w, r, false, err)
		return
	}
	if u == nil {
		p.socialRedirectError(w, r, false, fgauth.ErrSocialProfile)
		return
	}
	sess := wr.Session()
	sess.Forget("panel.impersonator", "panel.impersonate_user", "panel.impersonate_role", "panel.name", "panel.tenant")
	fgauth.ClearPasswordConfirmation(wr.Context())
	meta.TouchIdle(sess, time.Now())
	s, ok := p.sessionFromContext(wr.Context())
	if !ok {
		_ = lgauth.Logout(wr)
		p.socialRedirectError(w, r, false, fgauth.ErrNotAuthenticated)
		return
	}
	if _, status, _, _ := p.resolveTenant(r.WithContext(wr.Context()), s); status != 0 {
		_ = lgauth.Logout(wr)
		p.socialRedirectError(w, r, false, errSocialNoTenant)
		return
	}
	p.socialRedirect(w, r, "/", nil)
}

func (p *Panel) handleSocialStatus(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if p.cfg.Users == nil {
		writeSocialError(w, fgauth.ErrNotAuthenticated)
		return
	}
	u, err := p.cfg.Users.Find(r.Context(), s.UserID)
	if err != nil {
		coreErr(w, err)
		return
	}
	if u == nil {
		writeSocialError(w, fgauth.ErrNotAuthenticated)
		return
	}
	linked := linkedProvider(u)
	label := ""
	if linked != "" {
		label = providerLabel(linked)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"linked":    linked,
		"label":     label,
		"providers": p.cfg.Social.list(),
	})
}

func (p *Panel) handleSocialConnect(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if s.Impersonator != "" {
		writeSocialError(w, errSocialImpersonation)
		return
	}
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || !wr.HasSession() {
		writeSocialError(w, fgauth.ErrNoSession)
		return
	}
	name := r.PathValue("provider")
	if !p.cfg.Social.has(name) || p.cfg.Users == nil {
		writeSocialError(w, social.ErrNotConfigured)
		return
	}
	if !p.RequireConfirmation(w, r, s) {
		return
	}
	provider := social.Provider(name)
	if _, err := p.cfg.Social.providers.Options(provider); err != nil {
		p.log.Error("social provider credentials", "provider", name, "error", err)
		writeSocialError(w, social.ErrNotConfigured)
		return
	}
	location, err := finishSocialResponse(wr, p.cfg.Users.LinkSocialRedirect(wr, p.cfg.Social.providers, provider))
	if err != nil {
		if mapSocialError(err).status >= 500 {
			p.log.Error("social link failed", "error", err)
		}
		writeSocialError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": location})
}

func (p *Panel) handleSocialDisconnect(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if s.Impersonator != "" {
		writeSocialError(w, errSocialImpersonation)
		return
	}
	if p.cfg.Users == nil {
		writeSocialError(w, fgauth.ErrNotAuthenticated)
		return
	}
	u, err := p.cfg.Users.Find(r.Context(), s.UserID)
	if err != nil {
		coreErr(w, err)
		return
	}
	if u == nil {
		writeSocialError(w, fgauth.ErrNotAuthenticated)
		return
	}
	// A user without a local password cannot confirm one. Report why the
	// provider must stay connected instead of asking for an impossible password.
	noPassword := !socialBcrypt.MatchString(u.AuthPassword())
	if !noPassword && !p.RequireConfirmation(w, r, s) {
		return
	}
	if err := p.cfg.Users.UnlinkSocial(r.Context(), u); err != nil {
		if noPassword && errors.Is(err, fgauth.ErrPasswordNotConfirmed) {
			err = fgauth.ErrSocialUnlinkNoPassword
		}
		writeSocialError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "linked": ""})
}

// Social returns the panel's social sign-in configuration, or nil.
func (p *Panel) Social() *SocialAuth { return p.cfg.Social }
