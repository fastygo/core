package auth

import (
	"context"
	"errors"
	"testing"
)

func TestDevProviderAcceptsOnlyTestAccount(t *testing.T) {
	id, err := Dev{}.Authenticate(context.Background(), "admin", "admin@123")
	if err != nil || id.Role != "admin" {
		t.Fatalf("expected admin, got %+v %v", id, err)
	}
	for _, c := range [][2]string{{"admin", "wrong"}, {"root", "admin@123"}, {"", ""}} {
		if _, err := (Dev{}).Authenticate(context.Background(), c[0], c[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("%v: expected invalid credentials, got %v", c, err)
		}
	}
}

func TestChainWithoutProvidersIsDisabled(t *testing.T) {
	if _, _, err := (Chain{}).Authenticate(context.Background(), "admin", "admin@123"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected disabled, got %v", err)
	}
	id, provider, err := (Chain{Passwords: []PasswordProvider{Dev{}}}).Authenticate(context.Background(), "admin", "admin@123")
	if err != nil || provider != "dev" || id.Username != "admin" {
		t.Fatalf("unexpected %+v %s %v", id, provider, err)
	}
}
