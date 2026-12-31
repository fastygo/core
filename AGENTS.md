# AGENTS.md

fastygo/core: the domain-agnostic **admin core** (not the data core) on top of github.com/fastygo/server, with the
Svelte 5 panel UI and the design system. Starters such as fastygo/adminity and domain modules (fastygo/crm, fastygo/cms)
build on it. See [ADR-0001](docs/adr/ADR-0001-core-extracted-from-adminity.md) and [ADR-0006](docs/adr/ADR-0006-schema-first-svelte-pipeline.md).

## Rules

- English only in the repository.
- Commit to `main` only. Pull with rebase before pushing. No force-push. Tags and releases only with the owner's explicit OK.
- Dependency direction is `fastygo/server <- fastygo/core <- starters and modules`. Never import fastygo/crm,
  fastygo/cms, adminity or any other starter or module. Never duplicate storage, migrations, MCP, jobs or the media
  backend from fastygo/server; call them.
- Boundary rule: a feature every scenario needs goes into the core and into parity; a domain-only feature goes into a module.
- No CRM-, CMS- or other domain-specific rules in core packages.
- Read `docs/adr/` and `.project/` before changing architecture.
- Design ownership: `docs/ui-contract.md`, the skins in `packages/tokens/skins/`, `packages/specs/design/` and the
  Iconoir mapping belong to the design track.
- Schema-first UI only: screens are generated at build time (`web/src/generated/` is gitignored; no `html/template` admin runtime). Use `{ custom, src, props }` slots for custom logic.
- Do not edit `packages/ui` by hand; regenerate with `bun run generate`.
- Run `bun run specs:check` after changing specs.
- Icons: Iconoir solid only, from `packages/icons/solid/`.
- Never commit secrets or `data/`.

## Engineering standards

- DRY: one implementation per rule; share it through packages instead of copying between starters.
- KISS: small public APIs, no speculative abstractions.
- SOLID: packages depend on fastygo/server interfaces and the `auth` port, not on concrete modules.
- TDD: add or change a test before changing behavior; copied tests must keep passing.
- OOP: behavior lives with the type that owns the data (`panel.Panel`, `meta.Store`, `schema.Resource`).
- Vertical slices: group code by feature (records, trash, tenancy, roles, media, dashboards) with its tests.

## Commands

```sh
bun install
bun run generate:check
bun run specs:check
bun run specs:test
bun run check:ui
bun run test:ui
bun run build:ui
go vet ./...
go test ./...
```

## Layout

- `panel`, `schema`, `auth`, `meta`, `sanitize`: public Go packages of the admin layer.
- `uiassets`: visual acceptance tests.
- `web/`: Svelte 5 panel application (`@fastygo/core-panel`).
- `packages/tokens`, `packages/icons`, `packages/fonts`, `packages/specs`, `packages/ui`: design system workspace packages.
- `tools/codegen`: vendored UI8Kit generator.

## Design rules

- DRY: share tokens, dictionaries and runtime components instead of copying markup.
- KISS: prefer the smallest change that keeps behavior and tests clear.
- SOLID: one feature owns its handlers, specs and tests; depend on panel interfaces, not domain modules.
- TDD: add a failing test before changing behavior.
- OOP: keep state and rules with the type that owns them.

Skills: `.cursor/skills/add-feature` and `.cursor/skills/add-design-component`.
