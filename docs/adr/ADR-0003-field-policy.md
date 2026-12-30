# ADR-0003: Field policies instead of built-in managed fields

Status: accepted
Date: 2026-12-30

## Context

`schema.markManaged` marked `stage`, `status` and `pipeline` of the `deals` collection, and the whole
`audit_log` collection, read-only. That is CRM knowledge inside the domain-agnostic admin core.

## Decision

- Core derives resources from Entity v3 without marking any field read-only.
- `panel.FieldPolicy` is the neutral hook: `Dataset` and `Collection` select resources (empty means any),
  and `Fields` lists read-only fields (empty means the whole collection). Modules and starters register
  policies with `Panel.AddFieldPolicy`.
- fastygo/crm registers its rule from its `WorkflowProfile`: the workflow-owned fields of its deals collection
  and its audit log collection. Until it does, Adminity registers the same policy during the switch-over.
- CI runs `scripts/check-domain-neutral.sh`. It uses `go list -deps ./...` to fail on dependencies on
  fastygo/crm, fastygo/cms or adminity. It also fails on the identifiers `deals.`, `crm.`, `pipeline_id`
  and `markManaged`, and on `deal` or `deals` in Go string literals. Generic words such as `stage` are allowed
  because core also uses them for upload staging, builds and migrations. Tests and fixtures are excluded.

The list filter heuristic and tab and badge inference no longer special-case CRM field names.

## Presentation hints

Modules register display hints with panel.AddFieldPresentation, separately from the read-only rules
of panel.FieldPolicy. A FieldPresentation selects a dataset and collection and marks fields as badges
or filterable. FilterOrder optionally sets the order of filters; otherwise filters keep schema order.
Core infers no domain-specific fields. Hints without a matching registration leave inferred presentation unchanged.
