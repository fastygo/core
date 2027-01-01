package panel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/ports"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
	"github.com/fastygo/core/storage"
)

const backupFormatVersion = 2

type backupPayload struct {
	Version   int                        `json:"version,omitempty"`
	Tenant    string                     `json:"tenant"`
	CreatedAt string                     `json:"createdAt,omitempty"`
	Datasets  map[string]json.RawMessage `json:"datasets"`
	Panel     backupPanel                `json:"panel"`
}

type backupFile struct {
	backupPayload
	SHA256 string `json:"sha256,omitempty"`
}

type backupPanel struct {
	Roles         []meta.Role               `json:"roles,omitempty"`
	Users         []map[string]string       `json:"users,omitempty"`
	Activity      []meta.Activity           `json:"activity,omitempty"`
	Uploads       []backupUpload            `json:"uploads"`
	Views         []meta.BackupView         `json:"views,omitempty"`
	Notifications []meta.BackupNotification `json:"notifications,omitempty"`
	Profiles      []meta.Profile            `json:"profiles,omitempty"`
	AppSettings   map[string]string         `json:"appSettings,omitempty"`
}

type backupUpload struct {
	Digest     string `json:"digest"`
	Name       string `json:"name"`
	MIME       string `json:"mime"`
	Image      bool   `json:"image"`
	Size       int    `json:"size"`
	Alt        string `json:"alt,omitempty"`
	Trashed    bool   `json:"trashed,omitempty"`
	UploadedBy string `json:"uploadedBy"`
	CreatedAt  string `json:"createdAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
	Data       string `json:"data"`
}

func backupChecksum(p backupPayload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// syncDiskBackups discovers self-describing backup files present in the backup
// store (for example copied into a fresh installation's backups directory) and
// registers those belonging to the active tenant in the metadata index.
func (p *Panel) syncDiskBackups(ctx context.Context) error {
	lister, ok := p.cfg.Backups.(storage.Lister)
	if !ok {
		return nil
	}
	keys, err := lister.List(ctx, "backups")
	if err != nil {
		return err
	}
	tid := activeTenantID(ctx)
	for _, key := range keys {
		name := filepath.Base(key)
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if has, err := p.meta.HasBackup(ctx, tid, name); err != nil {
			return err
		} else if has {
			continue
		}
		data, err := p.cfg.Backups.Get(ctx, key)
		if err != nil {
			continue
		}
		var hdr struct {
			Tenant    string `json:"tenant"`
			CreatedAt string `json:"createdAt"`
		}
		if json.Unmarshal(data, &hdr) != nil {
			continue
		}
		if hdr.Tenant != "" && hdr.Tenant != tid {
			continue
		}
		if hdr.Tenant == "" && tid != meta.DefaultTenant {
			continue
		}
		createdAt := time.Now().UTC()
		if hdr.CreatedAt != "" {
			if parsed, err := time.Parse(time.RFC3339, hdr.CreatedAt); err == nil {
				createdAt = parsed
			}
		}
		_ = p.meta.PutBackup(ctx, meta.Backup{
			TenantID:  tid,
			Name:      name,
			CreatedAt: createdAt,
			Size:      int64(len(data)),
			Kind:      "imported",
		})
	}
	return nil
}

type decodedUpload struct {
	meta  backupUpload
	bytes []byte
}

// RestoreBackup brings the active tenant back to a backup: dataset records, roles, users,
// saved views, notifications, profiles, app settings and uploads. Records created after the
// backup in the restored datasets are deleted. A backup of another tenant is refused.
func (p *Panel) RestoreBackup(ctx context.Context, name string) error {
	tid := activeTenantID(ctx)
	name = filepath.Base(name)
	ok, err := p.meta.HasBackup(ctx, tid, name)
	if err != nil {
		return err
	}
	if !ok {
		if err := p.syncDiskBackups(ctx); err != nil {
			return err
		}
		ok, err = p.meta.HasBackup(ctx, tid, name)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: backup %s", domain.ErrNotFound, name)
		}
	}
	data, err := p.backupData(name)
	if err != nil {
		return fmt.Errorf("%w: backup %s", domain.ErrNotFound, name)
	}
	var bk backupFile
	if err := json.Unmarshal(data, &bk); err != nil {
		return fmt.Errorf("%w: backup is not valid JSON", domain.ErrValidation)
	}
	if bk.Tenant != "" && bk.Tenant != tid {
		return fmt.Errorf("%w: backup belongs to another tenant", domain.ErrForbidden)
	}
	if bk.SHA256 != "" {
		want, err := backupChecksum(bk.backupPayload)
		if err != nil || !strings.EqualFold(want, bk.SHA256) {
			return fmt.Errorf("%w: backup checksum mismatch", domain.ErrValidation)
		}
	}

	sc := tenantOf(ctx)
	columnSplit := sc != nil && sc.column != ""
	rs, err := p.resources(ctx)
	if err != nil {
		return err
	}
	tombstones, err := p.meta.ErasureTombstones(ctx, tid)
	if err != nil {
		return err
	}
	isErased := func(ds, col, id string) bool {
		for _, tb := range tombstones {
			if tb.Dataset == ds && tb.RecordID == id && (tb.Collection == "" || tb.Collection == col) {
				return true
			}
		}
		return false
	}

	// Pre-validate every dataset and upload before writing anything so a corrupt or
	// refused backup makes zero changes.
	type decodedDataset struct {
		id   string
		cols map[string][]Row
	}
	var decodedDatasets []decodedDataset
	for dsID, raw := range bk.Datasets {
		if !p.datasetAllowed(ctx, dsID) {
			continue
		}
		if columnSplit {
			var cols map[string][]Row
			if err := json.Unmarshal(raw, &cols); err != nil {
				return fmt.Errorf("%w: backup dataset %s", domain.ErrValidation, dsID)
			}
			for _, res := range rs {
				if res.Dataset == dsID {
					if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
						return err
					}
				}
			}
			decodedDatasets = append(decodedDatasets, decodedDataset{id: dsID, cols: cols})
			continue
		}
		var snap domain.Snapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return fmt.Errorf("%w: backup dataset %s", domain.ErrValidation, dsID)
		}
		cols := map[string][]Row{}
		for colName, recs := range snap.Collections {
			rows := make([]Row, 0, len(recs))
			for _, rec := range recs {
				rows = append(rows, rowOf(rec))
			}
			cols[colName] = rows
		}
		decodedDatasets = append(decodedDatasets, decodedDataset{id: dsID, cols: cols})
	}

	decodedUploads := make([]decodedUpload, 0, len(bk.Panel.Uploads))
	for _, u := range bk.Panel.Uploads {
		var b []byte
		if u.Data != "" {
			var err error
			b, err = base64.StdEncoding.DecodeString(u.Data)
			if err != nil {
				return fmt.Errorf("%w: upload %s", domain.ErrValidation, u.Name)
			}
			if u.Digest != "" {
				sum := sha256.Sum256(b)
				if hex.EncodeToString(sum[:]) != strings.TrimPrefix(u.Digest, blobPrefix) {
					return fmt.Errorf("%w: upload %s digest mismatch", domain.ErrValidation, u.Name)
				}
			}
		}
		decodedUploads = append(decodedUploads, decodedUpload{meta: u, bytes: b})
	}

	// Restore each dataset inside its own store transaction so partial writes roll back cleanly.
	for _, ds := range decodedDatasets {
		err := p.svc.Atomic(ports.WithDatasets(ctx, ds.id), func(txCtx context.Context) error {
			for _, res := range rs {
				if res.Dataset != ds.id {
					continue
				}
				if err := p.restoreRows(txCtx, res, ds.cols[res.Collection], columnSplit, isErased); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	for _, role := range bk.Panel.Roles {
		if err := p.meta.PutRole(ctx, role); err != nil {
			return err
		}
	}
	for _, u := range bk.Panel.Users {
		if err := p.meta.PutUser(ctx, u["username"], u["name"], u["role"]); err != nil {
			return err
		}
	}
	if bk.Panel.Views != nil {
		if err := p.meta.ReplaceViews(ctx, tid, bk.Panel.Views); err != nil {
			return err
		}
	}
	if bk.Panel.Notifications != nil {
		if err := p.meta.ReplaceNotifications(ctx, tid, bk.Panel.Notifications); err != nil {
			return err
		}
	}
	for _, pr := range bk.Panel.Profiles {
		if err := p.meta.PutProfile(ctx, pr); err != nil {
			return err
		}
	}
	if len(bk.Panel.AppSettings) > 0 {
		if err := p.meta.PutAppSettings(ctx, tid, bk.Panel.AppSettings); err != nil {
			return err
		}
		p.forgetTenantAuthConfig(tid)
	}

	if bk.Panel.Uploads != nil {
		if err := p.restoreUploads(ctx, tid, decodedUploads); err != nil {
			return err
		}
	}

	for _, tb := range tombstones {
		if err := p.meta.DeleteHistoryForRecord(ctx, tid, tb.Dataset, tb.Collection, tb.RecordID); err != nil {
			return err
		}
	}
	if err := p.scrubHistoryPIINow(ctx); err != nil {
		return err
	}
	return p.runRestoreHooks(ctx)
}

func (p *Panel) restoreUploads(ctx context.Context, tid string, uploads []decodedUpload) error {
	if p.cfg.Media != nil {
		for _, du := range uploads {
			if len(du.bytes) == 0 {
				continue
			}
			if bs, ok := p.cfg.Media.(ports.BlobStreamStore); ok {
				if _, _, err := bs.PutBlobStream(ctx, bytes.NewReader(du.bytes)); err != nil {
					return err
				}
			} else if _, err := p.cfg.Media.PutBlob(ctx, du.bytes); err != nil {
				return err
			}
		}
	}
	if p.svc != nil {
		if err := p.ensureMediaDataset(ctx); err != nil {
			return err
		}
		if err := p.registerMediaTenant(ctx); err != nil {
			return err
		}
		admin := domain.OfflinePrincipal{}
		existing, err := p.svc.ListRecords(ctx, admin, p.mediaDataset(), mediaCollection)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		byID := map[string]domain.Record{}
		for _, rec := range existing {
			byID[rec.ID] = rec
		}
		keep := map[string]bool{}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, du := range uploads {
			u := du.meta
			digest := strings.TrimPrefix(u.Digest, blobPrefix)
			if digest == "" && len(du.bytes) > 0 {
				sum := sha256.Sum256(du.bytes)
				digest = hex.EncodeToString(sum[:])
			}
			if digest == "" {
				continue
			}
			size := int64(u.Size)
			if size == 0 && len(du.bytes) > 0 {
				size = int64(len(du.bytes))
			}
			created := u.CreatedAt
			if created == "" {
				created = now
			}
			updated := u.UpdatedAt
			if updated == "" {
				updated = created
			}
			id := mediaRecordID(tid, digest)
			keep[id] = true
			fields := map[string]any{
				"digest": digest, "filename": u.Name, "mime": u.MIME, "size": size, "alt": u.Alt,
				"tenant": tid, "trashed": u.Trashed, "image": u.Image, "uploadedBy": u.UploadedBy,
				"uploadedAt": created, "createdAt": created, "updatedAt": updated,
			}
			if cur, ok := byID[id]; ok {
				if _, err := p.svc.PatchRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields, cur.Version); err != nil {
					return err
				}
			} else {
				if _, err := p.svc.CreateRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields); err != nil {
					return err
				}
			}
		}
		for _, rec := range existing {
			if str(rec.Data["tenant"]) == tid && !keep[rec.ID] {
				if _, err := p.svc.DeleteRecord(ctx, admin, p.mediaDataset(), mediaCollection, rec.ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// restoreRows writes the backed-up rows back and deletes records that are not in the backup.
// With tenantOnly, records of other tenants in a column-split dataset are left alone.
func (p *Panel) restoreRows(ctx context.Context, res schema.Resource, rows []Row, tenantOnly bool, isErased func(ds, col, id string) bool) error {
	if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
		return err
	}
	admin := domain.OfflinePrincipal{}
	keep := map[string]bool{}
	current, err := p.svc.ListRecords(ctx, admin, res.Dataset, res.Collection)
	if err != nil {
		return err
	}
	exists := map[string]domain.Record{}
	for _, rec := range current {
		exists[rec.ID] = rec
	}
	for _, row := range rows {
		if isErased != nil && isErased(res.Dataset, res.Collection, row.ID) {
			continue
		}
		if tenantOnly && !recordInTenant(ctx, res, row.Data) {
			continue
		}
		keep[row.ID] = true
		if _, ok := exists[row.ID]; ok {
			if _, err := p.svc.PatchRecord(ctx, admin, res.Dataset, res.Collection, row.ID, p.uniqueData(ctx, res.Dataset, res.Collection, row.Data, true), exists[row.ID].Version); err != nil {
				return err
			}
			continue
		}
		if _, err := p.svc.CreateRecord(ctx, admin, res.Dataset, res.Collection, row.ID, p.uniqueData(ctx, res.Dataset, res.Collection, row.Data, false)); err != nil {
			return err
		}
	}
	for _, rec := range current {
		if (!tenantOnly || recordInTenant(ctx, res, rec.Data)) && !keep[rec.ID] {
			if _, err := p.svc.DeleteRecord(ctx, admin, res.Dataset, res.Collection, rec.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
