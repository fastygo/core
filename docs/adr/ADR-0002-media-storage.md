# ADR-0002: Media storage

Status: accepted
Date: 2026-12-30

## Context

Adminity stored uploads as content-addressed files in `<data>/uploads/<digest>` and their metadata in the panel
metadata table `uploads`. That duplicates the media backend of fastygo/server, which already stores
content-addressed blobs through `ports.MediaStore`. The admin core must use fastygo/server instead (ADR-0001).

## Decision

- **Bytes** go to `ports.MediaStore.PutBlob`, passed as `panel.Config.Media`. The store returns
  `sha256:<hex>`; the panel API keeps exposing the bare hex digest, so existing URLs stay valid.
  Reads use `GetBlob`. Deduplication by digest is inherent: identical bytes share one blob.
- **Metadata** is a record in the Entity v3 `media` collection of a dedicated dataset
  (`panel.Config.MediaDataset`, default `panel-media`), written through `CoreService`. Fields: `digest`,
  `filename`, `mime`, `size`, `alt`, `tenant`, `trashed`, `image`, `uploadedBy`, `uploadedAt`.
  There is one record per tenant and digest; uploading the same bytes again updates that record.
  The meta `uploads` table is no longer written. The media dataset is hidden from the resource list,
  dashboards and backups; media is served by the uploads API.
- **Tenant isolation** uses the `tenant` field of the media record, as the old uploads index did.
- **Delete** moves the tenant's media record to the trash state (`trashed = true`). It does not delete the blob.
- **Garbage collection** is reference counted. `Panel.UnreferencedBlobs` lists blobs that no `media` record
  references, counting trashed records as references. `Panel.CollectBlobs` passes them to
  `panel.Config.BlobDeleter`. By default the panel deletes through the media store (`DeleteBlob`, fastygo/server a6edafd).
- **Size limit** is `panel.Config.MaxUploadBytes`, default 25 MB (previously 10 MB). The request body is limited
  with `http.MaxBytesReader` before the file is read, and the file size is checked before and after reading.
- **Backups are not media.** Core keeps a small backup-file storage interface, `storage.Blobs` with directory and
  memory backends (`panel.Config.Backups`), ported from Adminity's `internal/storage`. Uploads do not use it.

## fastygo/server gaps

- `ports.MediaStore` has no `DeleteBlob`. Until it exists, unreferenced blobs are reported but not removed.
- `PutBlob` and `GetBlob` take and return `[]byte`, so a whole upload is held in memory. Streaming with
  `io.Reader` would let large files pass through without buffering.

## Migration of existing file-based uploads (Adminity switch-over)

1. Pass the core store as `panel.Config.Media`.
2. For every row of the meta `uploads` table (all tenants), read `<data>/uploads/<digest>`, or the
   `uploads/<digest>` key of Adminity's storage adapter.
3. Check that the sha256 of the bytes equals `<digest>`, then call `PutBlob`.
4. Create the media record for (tenant, digest) with filename, mime, size, image flag and uploadedBy.
   Copy the original created_at into uploadedAt and createdAt, and updated_at into updatedAt.
   Legacy tables without updated_at use created_at for both. Store the original legacy list position
   in legacyOrder to preserve the order of uploads created within the same second.
   alt is empty and trashed is false.
   Existing media datasets are upgraded with these fields. On the first run, existing migrated records
   receive the same timestamps and order once; other metadata, including trash state, is kept.
   Later runs leave repaired records unchanged.

5. Compare the number of migrated records with the uploads rows, then keep the old files and table as a backup
   until the owner agrees to remove them.

Rows whose file is missing are logged and skipped.
