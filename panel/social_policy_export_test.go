package panel

import authconfig "github.com/fastygo/auth/config"

func TenantSocialProviderAllowedForTest(p *Panel, sp authconfig.SocialProvider) bool {
	return len(validateTenantSocialProvider(p.cfg.Social.defaultProviders(), sp, 0, p.cfg.Dev)) == 0
}

func SocialEnvForTest(p *Panel, name string) string { return p.socialEnv(name) }
