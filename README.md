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

The admin core aims at 1:1 feature parity with the reference admin panel; see [the parity matrix](docs/parity-tungsten.md) for the current status. Domain modules add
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

Internal npm workspace packages:

| Package | Path | Content |
| --- | --- | --- |
| `@fastygo/core-tokens` | `packages/tokens` | Design tokens and skins Sky, Minimal, Grafite, each light and dark |
| `@fastygo/core-icons` | `packages/icons` | Iconoir solid icons, regular fallbacks, original fastygo icons, semantic mapping |
| `@fastygo/core-fonts` | `packages/fonts` | Bundled IBM Plex Sans |
| `@fastygo/core-specs` | `packages/specs` | JSON Schemas, validator and its tests (`validator/`), shared design component specs in `design/components/`, fields, screens, layouts, icons, i18n |
| `@fastygo/core-ui` | `packages/ui` | Generated UI8Kit primitives for Svelte 5 |
| `@fastygo/core-panel` | `web` | Svelte 5 panel application (private workspace) |

`tools/codegen` is the vendored UI8Kit generator that produces `packages/ui`.

## Published npm packages

`bun run build:npm` assembles two public packages in `dist/npm/` from the workspace sources:

- `@fastygo/ui`: Svelte 5 primitives, skins, tokens, icons, fonts, English and Russian translations, and the admin panel.
- `@fastygo/compose`: the `fastygo-compose` generator CLI, specification schemas and validator.

Install with `npm install @fastygo/ui @fastygo/compose svelte`. See [the UI README](npm/ui/README.md) and [the compose README](npm/compose/README.md).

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

## Generator CLI and schema-first pipeline

Admin screens are generated at build time. Entity v3 schemas define resources and fields, and screen specifications
define routes, data sources, actions and views. The core generator compiles those specifications into Svelte 5
components, Vite bundles them, and the application embeds the bundle in its Go binary with \`go:embed\`.

1. Define an Entity v3 schema for each domain collection in the data core.
2. Add screen specifications (\`en\` and \`ru\` translations) and list them in
   \`design/modules/<module>/manifest.json\`. Paths in the manifest are relative to the application root.
3. Export the full build-time contract with \`panel.ContractJSON(ctx)\`. It contains resources, custom actions,
   API operations and plugins. The HTTP endpoint \`GET <base>/api/contract\` returns only what the signed-in caller
   may access.
4. Run the generator with that contract. It validates the specifications and then the generated files read back from
   disk. An unknown resource, operation, action or filter field, or a malformed contract, fails the build before Vite
   runs.
5. Embed the resulting bundle in the Go application.

\`fastygo-compose\` (\`tools/compose/cli.ts\`) commands:

\`\`\`sh
# Generate design CSS from packages/specs/design
bun tools/compose/cli.ts design [--check]

# Generate the core screens from packages/specs/screens
bun tools/compose/cli.ts core-screens [--check]

# Generate or check an application's module screens
bun tools/compose/cli.ts screens --manifest design/modules/<module>/manifest.json \
  --out web/generated/<module> --contract /tmp/contract.json [--check]

# Generate all screens and bundle the panel; --mode check and --mode test run svelte-check and Vitest
bun tools/compose/cli.ts build --out cmd/app/dist --manifest design/modules/<module>/manifest.json \
  --contract /tmp/contract.json [--generated web/generated/<module>] [--mode build|check|test]
\`\`\`

An application pinned to core invokes the same CLI at
\`node_modules/@fastygo/core-workspace/tools/compose/cli.ts\`.

Generated screens are gitignored and must not be edited by hand. Change the schema or specification instead.
For custom screen logic, put a custom-component slot in the specification:
\`{ "custom": "ComponentName", "src": "path/to/Component.svelte", "props": { ... } }\`.
A screen with its own page route under \`/r/<dataset>/...\`, such as a board, sets \`"customRoute": true\`; its data
sources and actions are still validated. See
[ADR-0006](docs/adr/ADR-0006-schema-first-svelte-pipeline.md).

Sensitive actions—creating and revoking API keys, changing roles and users, restoring backups, removing PII flags,
bulk deletion and changing settings—require a recent password confirmation, which the panel stores in its metadata
store. Applications defer approved PII removals until confirmation and register them with \`panel.SetPIIUnflag\`.
Modules protect their own sensitive routes with \`panel.RequireConfirmation\`.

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

- Feature parity target: the reference admin panel described in [the parity matrix](docs/parity-tungsten.md).
- Icons: [Iconoir](https://iconoir.com) by Luca Burgio, MIT license (`packages/icons/LICENSE-iconoir`). `drag-handle` is an original fastygo icon.
- Font: IBM Plex Sans, SIL Open Font License 1.1 (`packages/fonts/LICENSE-OFL.txt`).

## Platform operator roles and upgrades

After upgrading to the split `ops` / `admin` roles, every former `admin` also has `ops`. On multi-organization (SaaS) installations, run `<app>:ops:list` and revoke `ops` from organization owners who should not operate the platform.

- `<app>:ops:list`: list all users holding `ops`.
- `<app>:user:revoke-role --username <username> --role ops`: remove one role without changing the user's password or display name. If no roles remain, the user becomes a `viewer`.

Removing `ops` from the last platform operator fails unless `--force` is passed to `<app>:user:revoke-role` or `<app>:make-user`; the same change through the user API or a backup restore returns 409 `last_operator`, and the API has no override.

Role changes through the user API and backup restore also update the authentication store.

Both commands apply a pending role upgrade before running. The server logs a warning at startup when more than one user holds `ops`, and the ops-only health plugin reports `ops_holders`. API tokens and MCP bearer tokens resolve their owner's current roles on every request, so revocation takes effect on the next request.

### Reloading tenant memberships

The running server checks the modification time of `tenants.json` (or `ADMINITY_TENANTS_CONFIG`) and reloads changed memberships before the next request. On Unix, sending `SIGHUP` reloads the file immediately. The whole file is validated before it replaces the configuration in memory. If the file is invalid or missing, the server logs an error and keeps the previous configuration. Changing the tenant column, or enabling or disabling multi-tenancy, requires a restart.

Modules that change memberships through a UI or API can use `Runtime.SetTenantMembership` or `Runtime.UpdateTenantsConfig`, which apply the change immediately after writing.

For systemd, add `ExecReload=/bin/kill -HUP $MAINPID` to the service section and run `systemctl reload <service>`.
