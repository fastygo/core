package panel_test

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("BCRYPT_ROUNDS") == "" {
		_ = os.Setenv("BCRYPT_ROUNDS", "4")
	}
	os.Exit(m.Run())
}
