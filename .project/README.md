# .project: fastygo/core

Architecture decisions and service level objectives for fastygo/core, the domain-agnostic admin core on top of
fastygo/server.

## Index

- [ADR-0001: Core extracted from Adminity](../docs/adr/ADR-0001-core-extracted-from-adminity.md)
- [ADR-0002: Media storage](../docs/adr/ADR-0002-media-storage.md)
- [ADR-0003: Field policies](../docs/adr/ADR-0003-field-policy.md)
- [SLO: Service level objectives](./SLO.md)

## Non-goals

- No storage, migrations, MCP protocol server, jobs or media backend; those belong to fastygo/server.
- No domain rules for CRM, CMS, PIM or other scenarios; those belong to modules.
