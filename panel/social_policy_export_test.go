package panel

import authconfig "github.com/fastygo/auth/config"

func TenantSocialProviderAllowedForTest(p *Panel, sp authconfig.SocialProvider) bool {
	cfg := authconfig.Defaults()
	cfg.Social.Providers = []authconfig.SocialProvider{sp}
	if authconfig.ValidateWithOptions(cfg, authconfig.Options{}) != nil {
		return false
	}
	return len(filterTenantSocial(cfg.Social.Providers, p.cfg.Dev)) == 1
}
