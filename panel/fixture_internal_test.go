package panel

import (
	"encoding/json"
	"os"
	"testing"
)

// salesModel returns the sales Entity v3 fixture used by the internal panel tests.
// It is a copy of the fastygo/crm sales preset, kept here so the core tests do not depend on a domain module.
func salesModel(t *testing.T) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("testdata/sales.entity.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
