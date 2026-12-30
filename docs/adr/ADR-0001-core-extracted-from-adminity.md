# ADR-0001: Core extracted from Adminity

Status: accepted
Date: 2026-12-30

## Context

The owner decided on 2026-12-30 to put the shared admin core in https://github.com/fastygo/core. Adminity
(fastygo/adminity) grew as one repository that mixes the admin panel with the CRM scenario. Adminity ADR-0010 (build
profiles) defines a domain-agnostic core that carries Tungsten parity, with CRM, CMS and PIM as modules. Updates to the
core and the design system must reach every starter, so they live in one shared repository.

The code, specifications, schemas, validator and its tests were extracted from fastygo/adminity `main` at `6c80316`.

## "Core" means the admin core

The headless data core already exists as github.com/fastygo/server: store drivers, migrations, `CoreService`, MCP, jobs
and the media backend. fastygo/core does not duplicate any of it. It imports fastygo/server and adds only the admin
layer: resources and forms derived from Entity v3, UI permissions and RBAC wiring, tenancy, dashboards, trash,
import/export, notifications, plugins, panel HTTP and UI glue, and the design system.

Dependency direction:

```
fastygo/server  <-  fastygo/core  <-  adminity (starter) + fastygo/crm / fastygo/cms (domain modules)
```

fastygo/core never imports a starter or a domain module.

## Decision

- One Go module, `github.com/fastygo/core`, with public packages `panel`, `schema`, `auth`, `meta`, `sanitize`
  (formerly `internal/` in Adminity) and `uiassets` for visual tests.
- The design system moves with the core: `packages/tokens` (skins Sky, Minimal, Grafite; light, dark, system),
  `packages/icons`, `packages/fonts`, `packages/specs` (JSON Schemas, validator and tests, shared component specs in
  `design/components/`) and `packages/ui`. They are npm workspace packages `@fastygo/core-*`.
- The Svelte 5 panel application `web/` moves with the core as the private workspace `@fastygo/core-panel`. It builds to
  `web/dist`; a starter embeds or serves that build.
- A starter keeps `design/modules/<module>/`, its module code and wiring, and optionally its own skin on top of the core
  tokens.

## Boundary rules

- A feature that every scenario needs goes into the core and into the parity matrix.
- A domain-only feature goes into a module (Entity v3 schemas, workflows and screen specs).
- When a module feature becomes necessary for every scenario, move it into the core as a generic feature.
- Storage, migrations, MCP protocol handling, jobs and the media backend stay in fastygo/server. If admin code
  duplicates them, replace the duplicate with a call to fastygo/server.

## Known leftovers

- `schema.markManaged` marks `deals.stage`, `deals.status` and `deals.pipeline` read-only. This is a CRM rule kept for
  behavioral parity; it moves to the CRM module through module presentation overrides.
- `meta` is a SQLite-only sidecar store for panel state. Adminity epic #2 phase 2 adds PostgreSQL. It stores panel
  state, not Entity records.
- Panel uploads are content-addressed files in the data directory plus an index in `meta`. fastygo/server has a
  content-addressed `ports.MediaStore`; the panel upload backend should be replaced with it.

## Consequences

Starters depend on a versioned fastygo/core instead of copying code. Until the boundary settles, changes land here and
in starters separately; semantic version tags are created only with the owner's OK.
