---
name: add-design-component
description: Add a design component spec and wire it into compose.
---

# Add a design component

1. Add `packages/specs/design/components/<name>.json` with tokens, states and a structured `noJs` behavior.
2. Register the component in the spec schema or component registry if the validator requires it.
3. Emit the component from `tools/compose/svelte-emitter.ts` using the same markup as the handwritten UI.
4. Add a compose test for the emitted markup.
5. Run `bun run specs:check`, `bun run compose:check` and `bun run compose:test`.
