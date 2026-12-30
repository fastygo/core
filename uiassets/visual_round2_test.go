package uiassets

import (
	"strings"
	"testing"
)

func TestSecondVisualAcceptanceCSS(t *testing.T) {
	css := read(t, "web", "src", "styles", "app.css")
	want := []string{
		"height: 32px; min-height: 32px; line-height: 24px;",
		".notif-button { position: relative; }",
		`:root[data-density="compact"] .notif-badge { top: -8px; right: -4px; }`,
		"position: absolute; top: -4px; right: -4px; z-index: 1;",
		"width: max-content; min-width: 16px; max-width: 100%;",
		".chart-legend .swatch { display: inline-block; width: 16px; height: 8px;",
		"position: absolute; top: 4px; left: 4px; width: 16px; height: 16px;",
		":root[data-density=\"compact\"] button[role=\"switch\"]::after { top: 4px; left: 4px; width: 8px; height: 8px; }",
		":root[data-density=\"compact\"] .empty .icon-svg { width: 16px; height: 16px; }",
		":root[data-density=\"compact\"] .nav .icon-svg,",
		":root[data-density=\"compact\"] input[type=\"date\"],",
		":root[data-density=\"compact\"] input[type=\"datetime-local\"],",
	}
	if strings.Contains(css, ".notif-button:has(.notif-badge) .icon-svg") {
		t.Error("the notification bell must stay in place when the badge appears")
	}
	for _, w := range want {
		if !strings.Contains(css, w) {
			t.Errorf("app.css is missing %q", w)
		}
	}
}
