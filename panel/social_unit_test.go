package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	fgauth "github.com/fastygo/auth"
	"go.laravel.com/auth/social"
)

func TestSocialErrorsHaveTranslations(t *testing.T) {
	frontend, err := os.ReadFile("../web/src/lib/social.ts")
	if err != nil {
		t.Fatal(err)
	}
	all := append(append([]socialFailure{}, socialFailures...), socialGenericFailure)
	for _, lang := range []string{"en", "ru"} {
		data, err := os.ReadFile("../packages/specs/i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var dict map[string]string
		if err := json.Unmarshal(data, &dict); err != nil {
			t.Fatal(err)
		}
		for _, f := range all {
			if strings.TrimSpace(dict[f.key]) == "" {
				t.Errorf("%s: missing translation %s", lang, f.key)
			}
			if f.err != nil {
				got := mapSocialError(fmt.Errorf("wrapped: %w", f.err))
				if got.code != f.code {
					t.Errorf("%v mapped to %s, want %s", f.err, got.code, f.code)
				}
			}
			if !strings.Contains(string(frontend), fmt.Sprintf("%q, %q", f.code, f.key)) {
				t.Errorf("frontend mapping missing for %s", f.code)
			}
		}
	}
	if got := mapSocialError(fgauth.ErrPasswordConfirmationRequired); got.code != "password_confirmation_required" {
		t.Errorf("confirmation alias: %s", got.code)
	}
	if got := mapSocialError(fmt.Errorf("wrapped: %w", errors.New("provider unavailable"))); got.code != "social_failed" {
		t.Errorf("unknown error: %s", got.code)
	}
	if got := mapSocialError(social.ErrDenied); got.code != "social_denied" {
		t.Errorf("denied: %s", got.code)
	}
}

func TestSocialProviderLabels(t *testing.T) {
	for name, want := range map[string]string{"google": "Google", "github": "GitHub", "microsoft": "Microsoft", "authfly": "Authfly", "company-sso": "Company sso"} {
		if got := providerLabel(name); got != want {
			t.Errorf("providerLabel(%q) = %q, want %q", name, got, want)
		}
	}
	var none *SocialAuth
	if none.Enabled() || len(none.list()) != 0 {
		t.Error("nil social configuration must be disabled")
	}
}
