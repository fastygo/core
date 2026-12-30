package uiassets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{".."}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestVisualAcceptanceCSS guards the sizes fixed after the visual acceptance at 15265fc.
func TestVisualAcceptanceCSS(t *testing.T) {
	css := read(t, "web", "src", "styles", "app.css")
	want := []string{
		`:root[data-density="compact"] .toolbar .search input[type="search"] { padding-left: 40px; }`,
		"top: 50%; transform: translateY(-50%);",
		"::placeholder { color: var(--muted-foreground); opacity: 1; }",
		"table.data tbody td, table.data tfoot td { height: 48px; }",
		"table.data thead th { height: 40px; }",
		`:root[data-density="compact"] table.data tbody td, :root[data-density="compact"] table.data tfoot td { height: 40px; }`,
		`:root[data-density="compact"] table.data thead th { height: 32px; }`,
		`:root[data-density="compact"] .tabs button { min-height: 32px; height: 32px; }`,
		".icon-svg { width: 16px; height: 16px;",
		".nav .icon-svg, .brand .logo .icon-svg, .empty .icon-svg { width: 24px; height: 24px; }",
		".palette { padding: 0; max-width: min(640px, calc(100vw - 32px)); margin-top: 64px; }",
		"box-shadow: inset 0 -1px 0 var(--border);",
	}
	for _, w := range want {
		if !strings.Contains(css, w) {
			t.Errorf("app.css is missing %q", w)
		}
	}
	if !strings.Contains(css, "table.data th button {") || !strings.Contains(css, "min-height: 32px; height: 32px; color: inherit") {
		t.Error("sort buttons should be 32px tall")
	}
}

func TestBundledFont(t *testing.T) {
	font := read(t, "packages", "fonts", "ibm-plex-sans.css")
	if !strings.Contains(font, "@font-face") || !strings.Contains(font, "IBM Plex Sans") {
		t.Error("IBM Plex Sans @font-face rules are missing")
	}
	if !strings.Contains(read(t, "packages", "fonts", "LICENSE-OFL.txt"), "SIL Open Font License") {
		t.Error("OFL license file is missing")
	}
	if !strings.Contains(read(t, "web", "src", "styles", "tokens.css"), "@fastygo/core-fonts/ibm-plex-sans.css") {
		t.Error("tokens.css should import the bundled font")
	}
	files, _ := filepath.Glob(filepath.Join("..", "packages", "fonts", "files", "*.woff2"))
	if len(files) < 12 {
		t.Errorf("expected bundled woff2 files, found %d", len(files))
	}
}
