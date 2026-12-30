# Adminity design tokens

Shadcn-compatible CSS variables in OKLCH for three skins:

- **Sky**: sky-blue primary; default skin.
- **Minimal**: neutral black and white.
- **Grafite**: graphite gray-blue.

Each skin supports light and dark mode. Radii use the UI8Kit scale (0, 4, 8, 12, 16px; full for pills). Controls are 40px high, or 32px in compact density.

## Loading and switching

The application already imports the individual files in `web/src/styles/tokens.css`:

```css
@import "../../../packages/tokens/tokens.css";
@import "../../../packages/tokens/skins/sky.css";
@import "../../../packages/tokens/skins/minimal.css";
@import "../../../packages/tokens/skins/grafite.css";
```

Alternatively, replace the three individual skin imports with `packages/tokens/skins/all-skins.css`, which combines the same skins. Keep the order Sky, Minimal, Grafite when importing individual files. Sky also provides the default when no skin is set. For Tailwind v4, import the skins after `@import "tailwindcss";`.

Use `getTheme`, `applyTheme`, `getSkin` and `applySkin` from `web/src/lib/prefs.ts`, or switch directly:

```js
const root = document.documentElement;
root.dataset.skin = "grafite"; // sky | minimal | grafite
localStorage.setItem("adminity.skin", root.dataset.skin);

const theme = "system"; // system | light | dark
localStorage.setItem("adminity.theme", theme);
const dark = theme === "dark" ||
  (theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
root.classList.toggle("dark", dark);
```

When the selected theme is System, listen for changes to `(prefers-color-scheme: dark)` and update the `dark` class immediately.

## Prevent a flash on first paint

`web/index.html` contains a synchronous inline script in `<head>`. The server replaces `__CSP_NONCE__` with the response's CSP nonce:

```html
<script nonce="__CSP_NONCE__">
(function () {
  try {
    var t = localStorage.getItem("adminity.theme") || "system";
    var dark = t === "dark" || (t === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.classList.toggle("dark", dark);
    document.documentElement.dataset.skin = localStorage.getItem("adminity.skin") || "sky";
    var l = localStorage.getItem("adminity.locale");
    if (l) document.documentElement.lang = l;
  } catch (e) {}
})();
<\/script>
```

Do not defer this script or load it as a module. On hydration, preserve the theme and skin already applied to `<html>`.

## Contrast

WCAG 2.x contrast ratios. Normal text requires at least 4.5:1.

| Skin | Mode | Foreground / background | Primary foreground / primary | Muted foreground / background |
| --- | --- | ---: | ---: | ---: |
| Sky | Light | 17.04:1 | 6.17:1 | 7.40:1 |
| Sky | Dark | 16.55:1 | 9.91:1 | 8.58:1 |
| Minimal | Light | 21.00:1 | 19.44:1 | 7.81:1 |
| Minimal | Dark | 19.08:1 | 17.36:1 | 9.13:1 |
| Grafite | Light | 16.92:1 | 10.87:1 | 7.46:1 |
| Grafite | Dark | 16.52:1 | 9.68:1 | 8.57:1 |

Run `python3 packages/tokens/scripts/check-contrast.py` from the repository root to check these and additional surface, sidebar, status, focus and chart pairs. All 162 checks pass.

## Overlay

Every skin defines `--overlay` (`color.overlay`): `oklch(0 0 0 / 0.5)` in light mode and `oklch(0 0 0 / 0.6)` in dark mode. Dialog and sheet backdrops use this token.
