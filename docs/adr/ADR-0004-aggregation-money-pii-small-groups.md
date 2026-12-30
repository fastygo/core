# ADR-0004: Aggregation, money, PII and small groups

Status: accepted

## Context

`panel.Aggregator` computes count, sum and avg over records a caller may read. Dashboard widgets use the same path. RustBot reviewed the first implementation.

## Decisions

1. **Money is never mixed across currencies.** A `sum` or `avg` of a money field that declares a `currencyField` must group by that currency field. Otherwise the request fails with a validation error (HTTP 422). A money field is one whose type, format or column is `money`, so a numeric field presented as money is covered too. When the result is grouped by currency and more than one currency appears, the overall `value` is set to 0; clients read the per-currency buckets.

2. **Average of money uses half-even rounding.** Money is stored in minor units, so an average is rounded to the nearest minor unit with round-half-to-even (`math.RoundToEven`). Example: the average of 2 and 3 is 2.5 and rounds to 2. Non-money averages are not rounded.

3. **Grouping and table widgets follow the record PII rules.** Rows are read through the same tenant-scoped, PII-stripping query used to read records. Grouping by a PII field (email, phone, and any field marked `pii`) without the `pii` grant puts every such row in one group whose key is `***`, so raw values are never returned as group keys. Summing or averaging a PII field without the grant skips those rows. Table widgets return rows with PII fields removed. The rule applies to the REST aggregate endpoint and to dashboard widgets alike.

## Known limitation

**Small groups can reveal an individual record.** A group with a count of 1 describes one record, and a masked or non-PII group key combined with a filter can still single someone out. This is not prevented by default. `AggregateQuery.MinGroupSize` (REST: `minGroupSize`) hides groups and time buckets with fewer records than the given size. It is off by default (0). It does not hide the overall count or value, and it does not stop differencing between two queries, so it reduces rather than removes the risk.

## Record history

History does not store PII values at all. For every field marked `pii` in the entity schema (the same field policy used when reading records), a history entry stores only `{field, changed: true}` together with who changed the record and when. Before and after values are kept only for fields that are not PII. A one-off migration (`record_history_pii_scrub_v1`) rewrites history rows written before this rule, on SQLite and PostgreSQL.

Reading history still applies the same masking as reading a record: a viewer without the `pii` grant does not receive PII fields, including the change markers. MCP agent scopes do not reveal PII by default.

The scrub migration key is derived from the sorted set of `pii`-marked fields across active resources (`record_history_pii_scrub_<hash>`), so adding `pii: true` to a new field (such as a contact's name) automatically triggers a one-time scrub for the updated field set.

**Sole proprietors (ИП) limitation:** company name fields stay non-PII because they normally identify legal entities, not individuals. For sole proprietors (ИП), the company name contains a person's full name; deployments that store sole proprietors must treat company names accordingly.
