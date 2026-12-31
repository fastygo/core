// Package auth defines the panel's authentication port and the development provider.
//
// The panel only depends on Provider, so a later Authfly (OIDC) adapter plugs in
// without touching the panel. The development provider accepts the fixed test
// account admin / admin@123 and exists only when development mode is on.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
)

// ErrInvalidCredentials is returned when a sign-in is refused.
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

// Provider authenticates people. Password providers implement PasswordProvider;
// redirect providers (OIDC, such as Authfly) will implement RedirectProvider.
type Provider interface {
	// Name identifies the provider, e.g. "dev" or "authfly".
	Name() string
}

// PasswordProvider checks a username and password.
type PasswordProvider interface {
	Provider
	Authenticate(ctx context.Context, username, password string) (Identity, error)
}

// AccountProvider is an optional port implemented by identity providers (such as Authfly)
// that support self-service password and email changes requiring current-password verification.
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

// DevUsername and DevPassword are the documented test credentials.
const (
	DevUsername = "admin"
	DevPassword = "admin@123"
)

// Dev is the development-only password provider.
type Dev struct{}

// Name implements Provider.
func (Dev) Name() string { return "dev" }

// Authenticate implements PasswordProvider with a constant-time comparison.
func (Dev) Authenticate(_ context.Context, username, password string) (Identity, error) {
	u := subtle.ConstantTimeCompare([]byte(username), []byte(DevUsername))
	p := subtle.ConstantTimeCompare([]byte(password), []byte(DevPassword))
	if u&p != 1 {
		return Identity{}, ErrInvalidCredentials
	}
	return Identity{ID: "dev:admin", Username: DevUsername, Name: "Admin", Role: "admin"}, nil
}

// Chain tries password providers in order.
type Chain struct {
	Passwords []PasswordProvider
	Redirect  RedirectProvider
}

// Authenticate tries each password provider.
func (c Chain) Authenticate(ctx context.Context, username, password string) (Identity, string, error) {
	if len(c.Passwords) == 0 {
		return Identity{}, "", ErrDisabled
	}
	for _, p := range c.Passwords {
		id, err := p.Authenticate(ctx, username, password)
		if err == nil {
			return id, p.Name(), nil
		}
		if !errors.Is(err, ErrInvalidCredentials) {
			return Identity{}, "", err
		}
	}
	return Identity{}, "", ErrInvalidCredentials
}
