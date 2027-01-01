package panel

import authconfig "github.com/fastygo/auth/config"

func TenantSocialProviderAllowedForTest(p *Panel, sp authconfig.SocialProvider) bool {
	cfg := authconfig.Defaults()
	cfg.Social.Providers = []authconfig.SocialProvider{sp}
	return authconfig.ValidateWithOptions(cfg, authConfigOptions(p.cfg.Dev)) == nil
}
