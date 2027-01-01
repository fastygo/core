package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/fastygo/auth/handlers"

	fgauth "github.com/fastygo/auth"
	"go.laravel.com/auth/social"
)

func TestSocialErrorsHaveTranslations(t *testing.T) {
	frontend, err := os.ReadFile("../web/src/lib/social.ts")
	if err != nil {
		t.Fatal(err)
	}
	all := socialErrorCases()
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
			if strings.TrimSpace(dict[f.Key]) == "" {
				t.Errorf("%s: missing translation %s", lang, f.Key)
			}
			if f.Err != nil {
				got := handlers.MapSocialError(fmt.Errorf("wrapped: %w", f.Err))
				if got.Code != f.Code {
					t.Errorf("%v mapped to %s, want %s", f.Err, got.Code, f.Code)
				}
			}
			if !strings.Contains(string(frontend), fmt.Sprintf("%q, %q", f.Code, f.Key)) {
				t.Errorf("frontend mapping missing for %s", f.Code)
			}
		}
	}
	if got := handlers.MapSocialError(fgauth.ErrPasswordConfirmationRequired); got.Code != "password_confirmation_required" {
		t.Errorf("confirmation alias: %s", got.Code)
	}
	if got := handlers.MapSocialError(fmt.Errorf("wrapped: %w", errors.New("provider unavailable"))); got.Code != "social_failed" {
		t.Errorf("unknown error: %s", got.Code)
	}
	if got := handlers.MapSocialError(social.ErrDenied); got.Code != "social_denied" {
		t.Errorf("denied: %s", got.Code)
	}
}

func TestSocialProviderLabels(t *testing.T) {
	for name, want := range map[string]string{"google": "Google", "github": "GitHub", "microsoft": "Microsoft", "authfly": "Authfly", "company-sso": "Company sso"} {
		if got := handlers.ProviderLabel(name); got != want {
			t.Errorf("providerLabel(%q) = %q, want %q", name, got, want)
		}
	}
	var none *SocialAuth
	if none.Enabled() || len(none.list()) != 0 {
		t.Error("nil social configuration must be disabled")
	}
}

// socialErrorCases lists the social failures the panel frontend translates.
func socialErrorCases() []handlers.SocialFailure {
	return []handlers.SocialFailure{
		{Err: fgauth.ErrSocialDifferentProvider, Code: "social_different_provider", Key: "socialErrDifferentProvider"},
		{Err: fgauth.ErrSocialEmailTaken, Code: "social_email_taken", Key: "socialErrEmailTaken"},
		{Err: fgauth.ErrSocialEmailNotVerified, Code: "social_email_not_verified", Key: "socialErrEmailNotVerified"},
		{Err: fgauth.ErrSocialProfile, Code: "social_profile", Key: "socialErrProfile"},
		{Err: fgauth.ErrSocialEmailRequired, Code: "social_email_required", Key: "socialErrEmailRequired"},
		{Err: fgauth.ErrSocialRegistrationDisabled, Code: "social_registration_disabled", Key: "socialErrRegistrationDisabled"},
		{Err: fgauth.ErrSocialAlreadyLinked, Code: "social_already_linked", Key: "socialErrAlreadyLinked"},
		{Err: fgauth.ErrSocialIdentityInUse, Code: "social_identity_in_use", Key: "socialErrIdentityInUse"},
		{Err: fgauth.ErrSocialUnlinkNoPassword, Code: "social_unlink_no_password", Key: "socialErrUnlinkNoPassword"},
		{Err: fgauth.ErrSocialCallbackMode, Code: "social_callback_mode", Key: "socialErrCallbackMode"},
		{Err: fgauth.ErrPasswordNotConfirmed, Code: "password_confirmation_required", Key: "socialErrPasswordNotConfirmed"},
		{Err: fgauth.ErrNotAuthenticated, Code: "social_unauthenticated", Key: "socialErrNotAuthenticated"},
		{Err: fgauth.ErrNoSession, Code: "social_no_session", Key: "socialErrNoSession"},
		{Err: social.ErrNotConfigured, Code: "social_not_configured", Key: "socialErrNotConfigured"},
		{Err: social.ErrDenied, Code: "social_denied", Key: "socialErrDenied"},
		{Err: social.ErrInvalidState, Code: "social_invalid_state", Key: "socialErrInvalidState"},
		{Err: handlers.ErrSocialImpersonation, Code: "social_impersonation", Key: "socialErrImpersonation"},
		{Err: fgauth.ErrTwoFactorNotStored, Code: "two_factor_not_stored", Key: "socialErrTwoFactorNotStored"},
		{Err: fgauth.ErrEmailVerificationNotStored, Code: "email_verification_not_stored", Key: "socialErrEmailVerificationNotStored"},
		{Code: "social_failed", Key: "socialErrFailed"},
	}
}
