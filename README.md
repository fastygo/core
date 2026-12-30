# fastygo/core

**"Core" here means the admin core, not the data core.** The headless data core already exists as
[github.com/fastygo/server](https://github.com/fastygo/server): storage drivers, migrations, `CoreService`, MCP, jobs and
the media backend. `fastygo/core` is the domain-agnostic **admin layer** on top of it: resources and forms derived from
Entity v3 schemas, UI permissions and RBAC wiring, tenancy, dashboards, trash, import/export, notifications, plugins,
panel HTTP glue, the Svelte 5 panel UI and the design system. It imports `fastygo/server` and never reimplements it.

Dependency direction:

```
fastygo/server  <-  fastygo/core  <-  adminity (starter) + fastygo/crm / fastygo/cms (domain modules)
```

The admin core carries 1:1 feature parity with [Tungsten](https://github.com/tungstengo/tungsten). Domain modules add
scenarios (CRM, CMS, PIM) as Entity v3 schemas, workflows and screen specifications; see
[ADR-0001](docs/adr/ADR-0001-core-extracted-from-adminity.md).

Source: extracted from [fastygo/adminity](https://github.com/fastygo/adminity) `main` at `c7c4612`; panel metadata store ported from `d60db30`.

## Packages

Go module `github.com/fastygo/core`:

| Package | Content |
| --- | --- |
| `panel` | Panel HTTP handler: sessions, CSRF, login, records, lists, forms, relations, trash, import/export, saved views, uploads UI, dashboards, notifications, plugins, roles, tenancy, profile, UI serving |
| `schema` | Entity v3 model to resource, column, control, filter and relation mapping |
| `auth` | Authentication port and providers (development login, provider chain) |
| `meta` | Panel metadata store (sessions, roles, users, trash, activity, logs, backups index, saved views, legacy upload index, notifications, profiles); SQLite and PostgreSQL |
| `sanitize` | HTML sanitizing and upload type checks |
| `uiassets` | Visual acceptance tests for the panel CSS and bundled fonts |

npm workspace packages (not published yet):

| Package | Path | Content |
| --- | --- | --- |
| `@fastygo/core-tokens` | `packages/tokens` | Design tokens and skins Sky, Minimal, Grafite, each light and dark |
| `@fastygo/core-icons` | `packages/icons` | Iconoir solid icons, regular fallbacks, original fastygo icons, semantic mapping |
| `@fastygo/core-fonts` | `packages/fonts` | Bundled IBM Plex Sans |
| `@fastygo/core-specs` | `packages/specs` | JSON Schemas, validator and its tests (`validator/`), shared design component specs in `design/components/`, fields, screens, layouts, icons, i18n |
| `@fastygo/core-ui` | `packages/ui` | Generated UI8Kit primitives for Svelte 5 |
| `@fastygo/core-panel` | `web` | Svelte 5 panel application (private workspace) |

`tools/codegen` is the vendored UI8Kit generator that produces `packages/ui`.

## How a starter consumes it

Go (until the first tag, pin a commit with a pseudo-version):

```sh
go get github.com/fastygo/core@main
```

```go
import (
    "github.com/fastygo/core/meta"
    "github.com/fastygo/core/panel"
)

p := panel.New(svc, metaStore, panel.Config{Path: "/admin", Brand: "My Admin", UI: uiFS})
mux.Handle(p.Path()+"/", p.Handler())
```

The starter opens `fastygo/server` stores, registers its domain modules, opens the panel metadata store and passes the
built UI as an `fs.FS`. Module-specific presentation (managed fields, presets, seeds) belongs to the starter or module.

Frontend: add the workspace packages as dependencies (for now through a git or workspace reference) and import them:

```css
@import "@fastygo/core-fonts/ibm-plex-sans.css";
@import "@fastygo/core-tokens/tokens.css";
@import "@fastygo/core-tokens/skins/sky.css";
```

A starter keeps only its module screen specs in `design/modules/<module>/`, its module code and, optionally, its own skin
on top of the core tokens.

## Development

```sh
bun install
bun run generate:check
bun run specs:check && bun run specs:test
bun run check:ui && bun run test:ui && bun run build:ui
go vet ./...
go test ./...
```

## Credits

- Feature parity target: [Tungsten](https://github.com/tungstengo/tungsten).
- Icons: [Iconoir](https://iconoir.com) by Luca Burgio, MIT license (`packages/icons/LICENSE-iconoir`). `drag-handle` is an original fastygo icon.
- Font: IBM Plex Sans, SIL Open Font License 1.1 (`packages/fonts/LICENSE-OFL.txt`).
- Arabic font: IBM Plex Sans Arabic, SIL Open Font License 1.1 (`packages/fonts/LICENSE-OFL-arabic.txt`), loaded only for the Arabic locale.
