# Adminity icons

Iconoir 7.12.2 icons for Adminity and the original fastygo `drag-handle` icon, following [ADR-0001](../../docs/adr/ADR-0001-architecture-and-layout.md). See [the icon mapping](../../docs/icons-map.md) for the complete correspondence with Tungsten.

- `solid/<name>.svg`: Iconoir solid icons and the original fastygo `drag-handle` icon, including Adminity semantic names.
- `regular/<name>.svg`: Iconoir regular icons, used only when no good solid icon exists.
- `mapping.json`: Adminity semantic name to `iconoir` (or `source` for an original icon), `variant` (`solid` or `regular`), Tungsten `lucide` name, relative `path`, and optional Tungsten menu `aliases`.
- `LICENSE-iconoir`: Iconoir's MIT license, Copyright (c) 2021 Luca Burgio. Retain it when redistributing these icons.

There are 148 semantic icons and 148 SVG files: 74 in `solid/` and 74 in `regular/`. The full Iconoir set is not bundled. `web/src/lib/Icon.svelte` resolves a name or Tungsten menu alias through `mapping.json`, then looks in `solid/` and `regular/`, and falls back to `database`.

`drag-handle` is an original fastygo icon, not an Iconoir icon. It is a grip of six filled circles (2 columns x 3 rows) on a 16x16 viewBox. In `mapping.json` it is marked with `source`: `fastygo`.

Every Iconoir SVG has a 24x24 viewBox. All mapped SVGs use `currentColor`. White and black occur only as mask or clipping geometry and do not paint a visible color.

```js
import mapping from "./mapping.json";
const user = mapping["user"]; // user.path === "regular/user.svg"
```

Use semantic names with `web/src/lib/Icon.svelte`, for example `<Icon name="delete" />`. To resolve a Tungsten menu name such as `home`, look for that name in each entry's `aliases`.

This directory contains static assets and needs no separate build step.
