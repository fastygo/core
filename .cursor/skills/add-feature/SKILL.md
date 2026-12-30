---
name: add-feature
description: Add a panel feature as a vertical slice with spec, API and tests.
---

# Add a feature

1. Describe the feature in a spec under `packages/specs` and validate with `bun run specs:check`.
2. Put server behavior in the owning `panel` file for that feature, not in an unrelated handler.
3. Keep core domain-neutral. Domain rules belong in a module.
4. Add a Go test that fails before the change and passes after it.
5. Add en and ru strings. Do not hard-code user-facing literals.
6. Run `go test ./...`, `bun run check:ui` and `scripts/check-domain-neutral.sh`.
