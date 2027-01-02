// Command lockapp is a minimal appkit application used by the single-instance
// lock tests. It is built by instance_lock_cli_test.go.
package main

import (
	laravel "go.laravel.com"

	"github.com/fastygo/core/appkit"
)

func main() {
	dev := true
	laravel.Run(appkit.Options(appkit.Config{AppName: "lockapp", Dev: &dev}))
}
