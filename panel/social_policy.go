package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	authconfig "github.com/fastygo/auth/config"
)

// Map upstream field paths such as social.providers[2].clientSecretEnv to the
// constructor's social.providers.2.clientSecretEnv.
var socialProviderField = regexp.MustCompile("^social\\.providers\\[([0-9]+)\\]\\.([A-Za-z]+)$")

func socialPolicyField(err error) (index int, field string, ve *authconfig.ValidationError) {
	if !errors.As(err, &ve) {
		return -1, "", nil
	}
	m := socialProviderField.FindStringSubmatch(ve.Field)
	if m == nil {
		return -1, "", nil
	}
	switch m[2] {
	case "clientIdEnv", "clientSecretEnv", "authorizeUrl", "tokenUrl", "userinfoUrl":
		i, _ := strconv.Atoi(m[1])
		return i, m[1] + "." + m[2], ve
	}
	return -1, "", nil
}

// loopbackHTTPError keeps HTTP endpoints limited to development and tests.
// Replace it with the upstream option once fastygo/auth provides one.
func loopbackHTTPError(p authconfig.SocialProvider, i int, dev bool) *authconfig.ValidationError {
	if dev || !isCustomSocial(p) {
		return nil
	}
	for _, f := range []struct{ key, value string }{
		{"authorizeUrl", p.AuthorizeURL}, {"tokenUrl", p.TokenURL}, {"userinfoUrl", p.UserinfoURL},
	} {
		if strings.HasPrefix(strings.ToLower(f.value), "http:") {
			return &authconfig.ValidationError{
				Field:   fmt.Sprintf("social.providers[%d].%s", i, f.key),
				Message: "must use HTTPS outside development and test mode",
			}
		}
	}
	return nil
}

func writeSocialPolicyError(w http.ResponseWriter, err error) bool {
	_, field, ve := socialPolicyField(err)
	if ve == nil {
		return false
	}
	code := "social_url_insecure"
	if strings.HasSuffix(field, "Env") {
		code = "social_env_not_allowed"
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
		"code": code, "message": ve.Error(), "fields": map[string]string{"social.providers." + field: ve.Message},
		"fieldCodes": map[string]string{"social.providers." + field: code},
	}})
	return true
}

func (p *Panel) writeTenantSocialPolicyError(w http.ResponseWriter, cfg authconfig.Config) bool {
	for i, sp := range cfg.Social.Providers {
		if err := loopbackHTTPError(sp, i, p.cfg.Dev); err != nil {
			return writeSocialPolicyError(w, err)
		}
	}
	return false
}

// loadStoredAuthConfig loads a saved configuration. When a configuration saved
// before the current social provider rules is invalid, only the offending
// providers are removed, so the other settings remain in effect.
func loadStoredAuthConfig(data []byte) (authconfig.Config, error) {
	cfg, err := authconfig.Load(data)
	if err == nil {
		return cfg, nil
	}
	original := err
	var root map[string]json.RawMessage
	var social map[string]json.RawMessage
	var providers []json.RawMessage
	if json.Unmarshal(data, &root) != nil || json.Unmarshal(root["social"], &social) != nil ||
		json.Unmarshal(social["providers"], &providers) != nil {
		return authconfig.Config{}, original
	}
	for err != nil {
		i, _, ve := socialPolicyField(err)
		if ve == nil || i < 0 || i >= len(providers) {
			return authconfig.Config{}, original
		}
		slog.Warn("ignore saved social provider that violates the security policy", "field", ve.Field)
		providers = slices.Delete(providers, i, i+1)
		social["providers"], _ = json.Marshal(providers)
		root["social"], _ = json.Marshal(social)
		updated, marshalErr := json.Marshal(root)
		if marshalErr != nil {
			return authconfig.Config{}, original
		}
		cfg, err = authconfig.Load(updated)
	}
	return cfg, nil
}

// filterTenantSocial removes loopback HTTP providers outside development.
func filterTenantSocial(providers []authconfig.SocialProvider, dev bool) []authconfig.SocialProvider {
	if dev {
		return providers
	}
	for i, p := range providers {
		if loopbackHTTPError(p, i, dev) != nil {
			out := make([]authconfig.SocialProvider, 0, len(providers))
			for j, q := range providers {
				if loopbackHTTPError(q, j, dev) == nil {
					out = append(out, q)
				}
			}
			return out
		}
	}
	return providers
}
