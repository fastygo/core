package panel

// AddCustomSocialCallbackForTest adds a custom social callback before mounting.
func AddCustomSocialCallbackForTest(p *Panel, path string) {
	p.startupSocial = &SocialAuth{union: &socialUnion{callbacks: []socialCallback{{path: path, provider: "google"}}}}
}
