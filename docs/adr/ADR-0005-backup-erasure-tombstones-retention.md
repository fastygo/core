# ADR-0005: Backup erasure tombstones and retention

Status: accepted
Date: 2026-12-30

## Context

Backups snapshot dataset records and panel metadata at a point in time. A record that contained PII may be permanently erased later (purged from trash or anonymized). Restoring an older backup would otherwise resurrect the erased record, its history or its media links, and older backup files themselves still hold snapshots from before the erasure.

## Decisions

1. **Erasure tombstones live outside backups.** The panel metadata store keeps an `erasure_tombstones` table (`{tenant_id, dataset, collection, record_id, erased_at}`). It stores no PII and is never included in backup files.
2. **Tombstones are written on permanent erasure only.** Purging a record from trash (`DELETE ...?force=1` / bulk `forceDelete`) or calling `Panel.RecordErasure` during anonymization writes a tombstone and deletes the record's history rows. A normal soft delete to trash does not write a tombstone, so a routine restore still brings back records that were only trashed.
3. **Restore reapplies tombstones and scrubs history.** `Panel.RestoreBackup` loads the tenant's erasure tombstones, refuses to restore any tombstoned record (including its media attachment links), deletes any existing copy or history rows of tombstoned records, and runs the history PII scrub (`scrubHistoryPIINow`) so backups created before `record_history_pii_scrub_v1` cannot leave PII values in `record_history`.
4. **Backup retention bounds how long old copies live.** `panel.Config.BackupRetentionDays` configures how many days backups are kept. When greater than zero, `CreateBackup` and `PruneBackups` delete backups older than `BackupRetentionDays` days from both metadata and blob storage. Old backup copies containing PII therefore disappear after N days.

## Backup checksum

The SHA-256 stored in a tenant backup detects file corruption, not tampering. Anyone who can edit the archive can recompute the digest. HMAC signing is a follow-up after the tag and is not implemented yet.
