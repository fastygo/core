// Package auth defines the panel's authentication ports on top of
// github.com/fastygo/auth and Laravel Go (go.laravel.com).
package auth

import (
	"context"
	"errors"
	"strings"

	fgauth "github.com/fastygo/auth"
	"go.laravel.com/hash"
)

// ErrInvalidCredentials is returned when a sign-in or password check is refused.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrDisabled is returned when no provider can sign users in.
var ErrDisabled = errors.New("sign-in is disabled")

// Identity is a signed-in person as the panel sees them.
type Identity struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"`
}

// Provider authenticates people. Redirect providers (OIDC, such as Authfly)
// implement RedirectProvider.
type Provider interface {
	// Name identifies the provider, e.g. "local" or "authfly".
	Name() string
}

// AccountProvider is implemented by identity providers that support self-service
// password and email changes requiring current-password verification.
type AccountProvider interface {
	ChangePassword(ctx context.Context, username, currentPassword, newPassword string) error
	ChangeEmail(ctx context.Context, username, currentPassword, newEmail string) error
}

// RedirectProvider starts and finishes a browser redirect sign-in (OIDC authorization code flow).
type RedirectProvider interface {
	Provider
	AuthCodeURL(state, nonce string) string
	Exchange(ctx context.Context, code, nonce string) (Identity, error)
}

// UsersAccountProvider implements AccountProvider over fastygo/auth's Entity v3
// Users provider using Laravel Go's hash package.
type UsersAccountProvider struct {
	Users *fgauth.Users
}

// NewUsersAccountProvider returns an AccountProvider backed by users.
func NewUsersAccountProvider(users *fgauth.Users) *UsersAccountProvider {
	return &UsersAccountProvider{Users: users}
}

// ChangePassword verifies currentPassword and hashes and stores newPassword.
func (a *UsersAccountProvider) ChangePassword(ctx context.Context, login, currentPassword, newPassword string) error {
	if a == nil || a.Users == nil {
		return ErrDisabled
	}
	u, err := a.Users.FindForLogin(ctx, strings.TrimSpace(login))
	if err != nil {
		return err
	}
	if u == nil || u.AuthPassword() == "" || !hash.Check(currentPassword, u.AuthPassword()) {
		return ErrInvalidCredentials
	}
	hashed, err := hash.Hasher{}.Make(newPassword)
	if err != nil {
		return err
	}
	return a.Users.UpdatePassword(ctx, u, hashed)
}

// ChangeEmail verifies currentPassword and updates the user's email address.
func (a *UsersAccountProvider) ChangeEmail(ctx context.Context, login, currentPassword, newEmail string) error {
	if a == nil || a.Users == nil {
		return ErrDisabled
	}
	u, err := a.Users.FindForLogin(ctx, strings.TrimSpace(login))
	if err != nil {
		return err
	}
	if u == nil || u.AuthPassword() == "" || !hash.Check(currentPassword, u.AuthPassword()) {
		return ErrInvalidCredentials
	}
	return a.Users.UpdateEmail(ctx, u, newEmail)
}
