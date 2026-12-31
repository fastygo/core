---
name: add-feature
description: Add a panel feature as a vertical slice with spec, API, contract and tests.
---

# Add a feature

1. Describe the feature in a spec under `packages/specs` (use a `custom` slot node for custom Svelte components) and validate with `bun run specs:check`.
2. Put server behavior in the owning `panel` file for that feature, not in an unrelated handler. Keep `Panel.Contract` / `GET /api/contract` and `panel/testdata/openapi.json` current.
3. Keep core domain-neutral. Domain rules belong in a module.
4. Generated screens (`web/src/generated/`) are build-time artifacts and gitignored — never hand-edit or commit them.
5. Add a Go test (and Vitest test for UI) that fails before the change and passes after it.
6. Add `en` and `ru` strings only. Do not hard-code user-facing literals.
7. Run `bun run compose:check`, `bun run check:ui`, `bun run test:ui`, `go test ./...`, and `scripts/check-domain-neutral.sh`.
