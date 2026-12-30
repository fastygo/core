package panel

import (
	"os"
	"strings"
	"testing"
)

func TestMCPDigestComparisonAndCryptoSource(t *testing.T) {
	token := "fmk_public.secret"
	if !mcpDigestMatches(token, hashMCPToken(token)) {
		t.Fatal("matching digest rejected")
	}
	if mcpDigestMatches(token+"x", hashMCPToken(token)) || mcpDigestMatches(token, "") {
		t.Fatal("mismatching digest accepted")
	}
	src, err := os.ReadFile("mcp_keys.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\"crypto/rand\"", "rand.Read(b)", "subtle.ConstantTimeCompare", "FindMCPKeyByPrefix"} {
		if !strings.Contains(string(src), want) {
			t.Errorf("mcp_keys.go does not use %s", want)
		}
	}
	if mcpSecretBytes*8 < 128 {
		t.Fatalf("secret has only %d bits", mcpSecretBytes*8)
	}
}
