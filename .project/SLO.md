# SLO: fastygo/core

| Objective | Target | How it is checked |
| --- | --- | --- |
| Panel API availability | 99.9% of authenticated requests succeed (non-5xx) | HTTP status in server logs |
| List page latency | p95 under 300 ms for datasets up to 10,000 records on SQLite | `go test -bench` in `panel` |
| Dashboard latency | p95 under 500 ms | benchmark |
| Panel UI bundle | raw JS + CSS under 600 KB | size of `web/dist/assets` after `bun run build:ui` |
| Security headers | every panel response carries CSP with a per-request nonce | `panel` tests |
| Dev login | never enabled unless development mode is explicit | `panel` tests |
| Tenant isolation | 0 cross-tenant reads or writes | `panel` tenancy tests |
| Generated UI | `packages/ui` matches the generator | `bun run generate:check` in CI |
| Specifications | every spec file validates against its JSON Schema | `bun run specs:check` and `specs:test` in CI |
| Skin contrast | WCAG AA for text pairs in every skin and mode | `packages/tokens/scripts/check-contrast.py` in CI |
| Dependency direction | 0 dependencies on fastygo/crm, fastygo/cms or adminity | CI module check |
