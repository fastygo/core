package panel

import (
	"errors"
	"net/http"
	"strings"
	"time"

	fgauth "github.com/fastygo/auth"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/web"

	"github.com/fastygo/core/meta"
)

func isRateLimitErr(err error) bool {
	if err == nil {
		return false
	}
	var we *web.Error
	if errors.As(err, &we) && we.Status == http.StatusTooManyRequests {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "too many")
}

func (p *Panel) handleTwoFactorChallenge(w http.ResponseWriter, r *http.Request) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil {
		writeErr(w, http.StatusInternalServerError, "no_session", "Session middleware is not configured.")
		return
	}
	var body struct {
		Code         string `json:"code"`
		RecoveryCode string `json:"recoveryCode"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	code := strings.TrimSpace(body.Code)
	if code == "" {
		code = strings.TrimSpace(body.RecoveryCode)
	}
	if code == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Verification code is required.")
		return
	}
	if err := lgauth.CompleteTwoFactorChallenge(wr, code); err != nil {
		if isRateLimitErr(err) {
			writeErr(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Wait a minute.")
			return
		}
		if errors.Is(err, lgauth.ErrUnauthenticated) {
			writeErr(w, http.StatusUnauthorized, "challenge_expired", "Your sign-in challenge expired. Sign in again.")
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, "invalid_code", "The verification code is invalid.")
		return
	}
	for _, k := range []string{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role", "panel.name"} {
		wr.Session().Forget(k)
	}
	meta.TouchIdle(wr.Session(), time.Now())
	s, ok := p.sessionFromContext(wr.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
		return
	}
	ctx, status, code, msg := p.resolveTenant(r.WithContext(wr.Context()), s)
	if status != 0 {
		writeErr(w, status, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, p.me(ctx, s))
}

func (p *Panel) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request, s meta.Session) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "two_factor_unavailable", "Two-factor authentication is not available.")
		return
	}
	if err := lgauth.EnableTwoFactor(wr); err != nil {
		coreErr(w, err)
		return
	}
	setup, err := lgauth.PendingTwoFactorSetup(wr)
	if err != nil {
		coreErr(w, err)
		return
	}
	if setup == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": true})
		return
	}
	svg, err := setup.QRCodeSVG()
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":     setup.Secret(),
		"otpauthUrl": setup.OTPAuthURL(),
		"qrSvg":      svg,
	})
}

func (p *Panel) handleTwoFactorConfirm(w http.ResponseWriter, r *http.Request, s meta.Session) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "two_factor_unavailable", "Two-factor authentication is not available.")
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decode(r, &body); err != nil || strings.TrimSpace(body.Code) == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Verification code is required.")
		return
	}
	if err := lgauth.ConfirmTwoFactor(wr, strings.TrimSpace(body.Code)); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid_code", "The verification code is invalid.")
		return
	}
	var codes []string
	if fresh, err := p.cfg.Users.Find(r.Context(), s.UserID); err == nil && fresh != nil && fresh.TwoFactorCredentials() != nil {
		codes = fresh.TwoFactorCredentials().RecoveryCodes()
	}
	if codes == nil {
		codes = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recoveryCodes": codes})
}

func (p *Panel) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request, s meta.Session) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "two_factor_unavailable", "Two-factor authentication is not available.")
		return
	}
	if err := lgauth.DisableTwoFactor(wr); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) handleTwoFactorRecoveryCodes(w http.ResponseWriter, r *http.Request, s meta.Session) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "two_factor_unavailable", "Two-factor authentication is not available.")
		return
	}
	if err := lgauth.RegenerateRecoveryCodes(wr); err != nil {
		coreErr(w, err)
		return
	}
	var codes []string
	if fresh, err := p.cfg.Users.Find(r.Context(), s.UserID); err == nil && fresh != nil && fresh.TwoFactorCredentials() != nil {
		codes = fresh.TwoFactorCredentials().RecoveryCodes()
	}
	if codes == nil {
		codes = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func (p *Panel) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "password_reset_unavailable", "Password reset is not available.")
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	email := strings.TrimSpace(body.Email)
	if email == "" || !strings.Contains(email, "@") {
		writeFieldErrs(w, map[string]string{"email": "invalid"})
		return
	}
	if err := lgauth.SendResetLink[fgauth.User](wr, email); err != nil {
		p.log.Error("send password reset link", "error", err)
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "If an account matches that email, a password reset link has been sent.",
	})
}

func (p *Panel) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil || p.cfg.Users == nil {
		writeErr(w, http.StatusNotImplemented, "password_reset_unavailable", "Password reset is not available.")
		return
	}
	var body struct {
		Email    string `json:"email"`
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	errs := map[string]string{}
	email := strings.TrimSpace(body.Email)
	token := strings.TrimSpace(body.Token)
	if email == "" || !strings.Contains(email, "@") {
		errs["email"] = "invalid"
	}
	if token == "" {
		errs["token"] = "required"
	}
	if len(body.Password) < 8 {
		errs["password"] = "min 8 characters"
	}
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if _, err := lgauth.ResetPassword[fgauth.User](wr, email, token, body.Password); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid_token", "This password reset token is invalid or has expired.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
