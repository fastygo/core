# ADR-0006: Schema-first Svelte pipeline (supersedes html/template admin runtime)

- **Status:** Accepted (2026-12-31)
- **Supersedes:** Dual-runtime `html/template` admin runtime (`panel/html_runtime.go`, `-tags html`, `?gen=0` fallback)

## Context

Maintaining two parallel admin runtimes (a server-rendered `html/template` runtime and a Svelte 5 SPA) plus equivalence/fixture-DOM test harnesses duplicated UI logic and slowed 1:1 parity with Tungsten.

## Decision

1. **Single schema-first UI path:** Admin UI screens are compiled from Entity v3 schemas and JSON screen specs into Svelte 5 components, bundled by Vite, and embedded into the Go binary with `go:embed`. There is no `html/template` admin runtime and no `?gen=0` fallback.
2. **Core as the single provider:** `fastygo/core` provides the Go panel API, design primitives (`packages/ui`), skins (`packages/tokens`), and the `fastygo-compose` generator/bundler CLI (`tools/compose/cli.ts`).
3. **Machine-readable contract:** `panel.Panel` exposes `Contract(ctx)` / `ContractJSON(ctx)` and `GET <base>/api/contract` describing all resources, custom actions, API operations, and plugins. The generator consumes this contract to validate screens at build time.
4. **Build-time generated screens:** Generated screens (`web/src/generated/` in core, `web/generated/` in apps) are gitignored and never hand-edited.
5. **Custom-component slots:** App-specific custom UI logic is plugged into a spec via a `custom` slot node (`{ "custom": "ComponentName", "src": "path/to/Component.svelte", "props": { ... } }`) rather than editing generated code.
6. **Thin apps:** Applications such as `fastygo/adminity` keep only their own schemas, specs, actions, and `en`/`ru` i18n, invoking `fastygo-compose build` to produce the embedded bundle.

## Consequences

- One UI runtime to build, test, and keep at 1:1 Tungsten parity.
- Smaller, cleaner core and starter repos with no dual-runtime drift.
- Non-JS tenant switcher fallback (`panel/tenancy_fallback.go`) remains intact for strict tenancy safety.
