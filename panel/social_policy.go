package panel

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	authconfig "github.com/fastygo/auth/config"
)

// tenantSocialEnvPrefix is the namespace for credentials that tenant
// administrators may reference in the auth constructor.
const tenantSocialEnvPrefix = "FASTYGO_AUTH_SOCIAL_"

var tenantSocialEnvPattern = regexp.MustCompile("^[A-Z0-9_]+$")

func allowedTenantSocialEnv(name string) bool {
	suffix, ok := strings.CutPrefix(name, tenantSocialEnvPrefix)
	return ok && tenantSocialEnvPattern.MatchString(suffix)
}

type socialFieldError struct {
	Field   string // social.providers.<index>.<field>
	Code    string // social_env_not_allowed or social_url_insecure
	Message string
}

func secureSocialURL(raw string, dev bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if dev && u.Scheme == "http" {
		switch strings.ToLower(u.Hostname()) {
		case "localhost", "127.0.0.1", "::1":
			return true
		}
	}
	return false
}

// operatorSocialProvider reports whether p is an unchanged provider from the
// operator's static server configuration, which is not restricted.
func operatorSocialProvider(static []authconfig.SocialProvider, p authconfig.SocialProvider) bool {
	norm := func(sp authconfig.SocialProvider) authconfig.SocialProvider {
		if sp.Kind == "" {
			if sp.Name == "google" || sp.Name == "github" || sp.Name == "microsoft" {
				sp.Kind = "builtin"
			} else {
				sp.Kind = "oidc"
			}
		}
		if sp.Kind == "oidc" && len(sp.Scopes) == 0 {
			sp.Scopes = []string{"openid", "email", "profile"}
		}
		return sp
	}
	p = norm(p)
	for _, q := range static {
		q = norm(q)
		if slices.Equal(p.Scopes, q.Scopes) && equalSocialProviders(p, q) {
			return true
		}
	}
	return false
}

func equalSocialProviders(a, b authconfig.SocialProvider) bool {
	return a.Name == b.Name && a.Kind == b.Kind && a.ClientIDEnv == b.ClientIDEnv &&
		a.ClientSecretEnv == b.ClientSecretEnv && a.RedirectURL == b.RedirectURL &&
		a.Issuer == b.Issuer && a.AuthorizeURL == b.AuthorizeURL &&
		a.TokenURL == b.TokenURL && a.UserinfoURL == b.UserinfoURL
}

// validateTenantSocialProvider checks one tenant-configured provider. It is the
// single policy used by the constructor, the runtime configuration and startup.
func validateTenantSocialProvider(static []authconfig.SocialProvider, p authconfig.SocialProvider, i int, dev bool) []socialFieldError {
	if operatorSocialProvider(static, p) {
		return nil
	}
	var out []socialFieldError
	add := func(field, code, message string) {
		out = append(out, socialFieldError{Field: fmt.Sprintf("social.providers.%d.%s", i, field), Code: code, Message: message})
	}
	for _, f := range []struct{ key, value string }{
		{"clientIdEnv", p.ClientIDEnv},
		{"clientSecretEnv", p.ClientSecretEnv},
	} {
		if !allowedTenantSocialEnv(f.value) {
			add(f.key, "social_env_not_allowed", "must name an environment variable starting with "+tenantSocialEnvPrefix+" followed by uppercase letters, digits or underscores")
		}
	}
	if isCustomSocial(p) {
		for _, f := range []struct{ key, value string }{
			{"authorizeUrl", p.AuthorizeURL},
			{"tokenUrl", p.TokenURL},
			{"userinfoUrl", p.UserinfoURL},
		} {
			if !secureSocialURL(f.value, dev) {
				msg := "must be an HTTPS URL without user information"
				if dev {
					msg += " (HTTP is allowed only for localhost, 127.0.0.1 and ::1 in development)"
				}
				add(f.key, "social_url_insecure", msg)
			}
		}
	}
	return out
}

func (p *Panel) writeTenantSocialPolicyError(w http.ResponseWriter, cfg authconfig.Config) bool {
	fields := map[string]string{}
	codes := map[string]string{}
	var messages []string
	code := ""
	for i, sp := range cfg.Social.Providers {
		for _, e := range validateTenantSocialProvider(p.cfg.Social.defaultProviders(), sp, i, p.cfg.Dev) {
			fields[e.Field] = e.Message
			codes[e.Field] = e.Code
			if code == "" {
				code = e.Code
			}
			field := e.Field
			parts := strings.SplitN(field, ".", 4)
			messages = append(messages, fmt.Sprintf("social.providers[%s].%s %s", parts[2], parts[3], e.Message))
		}
	}
	if len(fields) == 0 {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
		"code": code, "message": strings.Join(messages, "; "), "fields": fields, "fieldCodes": codes,
	}})
	return true
}

// filterTenantSocial removes providers from saved configurations, including
// older ones, that violate the tenant policy. The input slice is not modified.

func filterTenantSocial(static, providers []authconfig.SocialProvider, dev bool) []authconfig.SocialProvider {
	if providers == nil {
		return nil
	}
	for i, sp := range providers {
		if len(validateTenantSocialProvider(static, sp, i, dev)) > 0 {
			out := make([]authconfig.SocialProvider, 0, len(providers))
			for j, q := range providers {
				if len(validateTenantSocialProvider(static, q, j, dev)) == 0 {
					out = append(out, q)
				}
			}
			return out
		}
	}
	return providers
}

func lookupSocialEnv(env func(string) string, name string) string {
	if env == nil {
		return os.Getenv(name)
	}
	return env(name)
}

// socialEnv implements handlers.Hooks.SocialEnv. It reads only tenant
// credential variables and the exact variables of operator-configured providers.
func (p *Panel) socialEnv(name string) string {
	allowed := allowedTenantSocialEnv(name)
	if !allowed && name != "" {
		for _, sp := range p.cfg.Social.defaultProviders() {
			if name == sp.ClientIDEnv || name == sp.ClientSecretEnv {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		return ""
	}
	var env func(string) string
	if p.startupSocial != nil {
		env = p.startupSocial.env
	}
	return lookupSocialEnv(env, name)
}
