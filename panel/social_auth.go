package panel

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode"

	fgauth "github.com/fastygo/auth"
	authconfig "github.com/fastygo/auth/config"
	laravel "go.laravel.com"
	"go.laravel.com/config"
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
	env       func(string) string
	union     *socialUnion
	dev       bool
}

// NewSocialAuth builds configured providers. Credentials are read later, when
// the Laravel Go application starts. Pass dev as true only in development or
// tests to allow HTTP endpoints on loopback addresses.
func NewSocialAuth(cfg authconfig.Config, env func(string) string, dev ...bool) (*SocialAuth, error) {
	d := len(dev) > 0 && dev[0]
	cfg.Social.Providers = slices.Clone(cfg.Social.Providers)
	p, err := fgauth.BuildSocialProvidersWithOptions(cfg.Social.Providers, env, authConfigOptions(d))
	if err != nil {
		return nil, err
	}
	return &SocialAuth{providers: p, config: cfg, env: env, dev: d}, nil
}

// LoadSocialAuth loads an auth.config.json file. Pass dev as true only in
// development or tests to allow HTTP endpoints on loopback addresses.
func LoadSocialAuth(path string, env func(string) string, dev ...bool) (*SocialAuth, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read auth config: %w", err)
	}
	s, err := parseSocialAuth(data, env, dev...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func parseSocialAuth(data []byte, env func(string) string, dev ...bool) (*SocialAuth, error) {
	cfg, err := authconfig.LoadWithOptions(data, authConfigOptions(len(dev) > 0 && dev[0]))
	if err != nil {
		return nil, err
	}
	return NewSocialAuth(cfg, env, dev...)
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
	if s.union == nil {
		return s.providers.Register(r)
	}
	if s.union.static != nil {
		if err := s.union.static.Register(r); err != nil {
			return err
		}
	}
	for _, p := range s.union.additional {
		if !isCustomSocial(p) {
			continue
		}
		one, err := fgauth.BuildSocialProvidersWithOptions([]authconfig.SocialProvider{p}, s.env, authConfigOptions(s.union.dev))
		if err != nil {
			return err
		}
		if err := one.Register(r); err != nil {
			s.union.log.Warn("tenant social provider is not registered", "provider", p.Name, "error", err)
		}
	}
	return nil
}

// ApplyBuiltin sets Google, GitHub and Microsoft clients on the framework configuration.
func (s *SocialAuth) ApplyBuiltin(target *config.Social) error {
	if !s.Enabled() {
		return nil
	}
	if s.union == nil {
		return s.providers.ApplyBuiltin(target)
	}
	if s.union.static != nil {
		return s.union.static.ApplyBuiltin(target)
	}
	return nil
}
