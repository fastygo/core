package panel

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	authconfig "github.com/fastygo/auth/config"
)

func authConfigOptions(dev bool) authconfig.Options {
	return authconfig.Options{AllowLoopbackHTTP: dev}
}

var socialProviderField = regexp.MustCompile(`^social\.providers\[([0-9]+)\]\.([A-Za-z]+)$`)

// Map upstream validation codes to the constructor's existing error codes.
func socialPolicyField(err error) (index int, code string, ve *authconfig.ValidationError) {
	if !errors.As(err, &ve) {
		return -1, "", nil
	}
	m := socialProviderField.FindStringSubmatch(ve.Field)
	if m == nil {
		return -1, "", nil
	}
	envField := m[2] == "clientIdEnv" || m[2] == "clientSecretEnv"
	urlField := m[2] == "authorizeUrl" || m[2] == "tokenUrl" || m[2] == "userinfoUrl"
	switch ve.Code {
	case authconfig.CodeEnvNotAllowed:
		code = "social_env_not_allowed"
	case authconfig.CodeInsecureURL, authconfig.CodeInvalidURL:
		if urlField {
			code = "social_url_insecure"
		}
	case authconfig.CodeRequired, authconfig.CodeInvalidFormat:
		if envField {
			code = "social_env_not_allowed"
		} else if urlField && ve.Code == authconfig.CodeRequired {
			code = "social_url_insecure"
		}
	}
	if code == "" {
		return -1, "", nil
	}
	i, _ := strconv.Atoi(m[1])
	return i, code, ve
}

func writeSocialPolicyError(w http.ResponseWriter, err error) bool {
	_, code, ve := socialPolicyField(err)
	if ve == nil {
		return false
	}
	// social.providers[2].clientSecretEnv becomes social.providers.2.clientSecretEnv.
	field := strings.NewReplacer("[", ".", "]", "").Replace(ve.Field)
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
		"code": code, "message": ve.Error(), "fields": map[string]string{field: ve.Message},
		"fieldCodes": map[string]string{field: code},
	}})
	return true
}

// loadStoredAuthConfig loads a saved configuration. When a configuration saved
// before the current social provider rules is invalid, only the offending
// providers are removed, so the other settings remain in effect.
func loadStoredAuthConfig(data []byte, options authconfig.Options) (authconfig.Config, error) {
	cfg, dropped, err := authconfig.LoadLenient(data, options)
	if err != nil {
		return authconfig.Config{}, err
	}
	for _, ve := range dropped {
		slog.Warn("ignore saved social provider that violates the security policy", "field", ve.Field)
	}
	return cfg, nil
}
