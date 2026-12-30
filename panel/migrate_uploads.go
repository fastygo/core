package panel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/fastygo/core/meta"

	"github.com/fastygo/server/pkg/domain"
)

// Migration of file-based uploads (ADR-0002, "Migration of existing file-based uploads").

// LegacyUploadReader returns the bytes of a file-based upload by its sha256 hex digest.
// A missing file returns an error that satisfies errors.Is(err, fs.ErrNotExist).
type LegacyUploadReader func(ctx context.Context, digest string) ([]byte, error)

// UploadMigration reports the result of MigrateFileUploads.
type UploadMigration struct {
	// Rows is the number of rows in the legacy meta uploads table, all tenants.
	Rows int
	// Migrated is the number of rows whose media record exists after the migration,
	// including records that already existed.
	Migrated int
	// Skipped lists "<tenant>/<digest>" rows whose file was missing or did not match its digest.
	Skipped []string
	// Repaired is the number of existing media records whose original timestamps and order were restored.
	Repaired int
}

// MigrateFileUploads copies file-based uploads recorded in the meta uploads table into
// Config.Media and the media collection. Existing media records keep their metadata; missing original timestamps and order are restored once.
// The legacy files and table are not modified. It is safe to run on every start.
func (p *Panel) MigrateFileUploads(ctx context.Context, read LegacyUploadReader) (UploadMigration, error) {
	var res UploadMigration
	if p.cfg.Media == nil {
		return res, ErrMediaNotConfigured
	}
	rows, err := p.meta.LegacyUploadsForMigration(ctx)
	if err != nil {
		return res, err
	}
	res.Rows = len(rows)
	if len(rows) == 0 {
		return res, nil
	}
	if err := p.ensureMediaDataset(ctx); err != nil {
		return res, err
	}
	admin := domain.OfflinePrincipal{}
	stored := map[string]bool{}
	for _, u := range rows {
		tenant := u.TenantID
		id := mediaRecordID(tenant, u.Digest)
		if cur, err := p.svc.GetRecord(ctx, admin, p.mediaDataset(), mediaCollection, id); err == nil {
			if cur.Data["legacyOrder"] == nil {
				if _, err := p.svc.PatchRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, legacyTimestamps(u), cur.Version); err != nil {
					return res, fmt.Errorf("repair upload %s/%s: %w", tenant, u.Digest, err)
				}
				res.Repaired++
			}
			res.Migrated++
			continue
		} else if !errors.Is(err, domain.ErrNotFound) {
			return res, err
		}
		if !validDigest(u.Digest) {
			res.Skipped = append(res.Skipped, tenant+"/"+u.Digest)
			continue
		}
		data, err := read(ctx, u.Digest)
		if err != nil {
			res.Skipped = append(res.Skipped, tenant+"/"+u.Digest)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != u.Digest {
			res.Skipped = append(res.Skipped, tenant+"/"+u.Digest)
			continue
		}
		if !stored[u.Digest] {
			got, err := p.cfg.Media.PutBlob(ctx, data)
			if err != nil {
				return res, fmt.Errorf("migrate upload %s: %w", u.Digest, err)
			}
			if got != blobPrefix+u.Digest {
				return res, fmt.Errorf("migrate upload %s: media store returned %s", u.Digest, got)
			}
			stored[u.Digest] = true
		}
		fields := map[string]any{
			"digest": u.Digest, "filename": u.Name, "mime": u.MIME, "size": int64(len(data)), "alt": "",
			"tenant": tenant, "trashed": false, "image": u.Image, "uploadedBy": u.UploadedBy,
		}
		for k, v := range legacyTimestamps(u) {
			fields[k] = v
		}
		if _, err := p.svc.CreateRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields); err != nil {
			return res, fmt.Errorf("migrate upload %s/%s: %w", tenant, u.Digest, err)
		}
		res.Migrated++
	}
	return res, nil
}

func legacyTimestamps(u meta.LegacyUpload) map[string]any {
	created := u.CreatedAt.UTC().Format(time.RFC3339Nano)
	updated := u.UpdatedAt.UTC().Format(time.RFC3339Nano)
	return map[string]any{
		"uploadedAt": created, "createdAt": created, "updatedAt": updated,
		"legacyOrder": int64(u.Order),
	}
}
