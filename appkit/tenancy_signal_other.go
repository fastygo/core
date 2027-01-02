//go:build !unix

package appkit

// Other platforms, including Windows, apply changes through modification-time checks.
func (r *tenantsReloader) listenReloadSignal() func() error {
	return func() error { return nil }
}
