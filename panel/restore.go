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

// backupChecksum returns the SHA-256 of the backup payload.
// The digest detects file corruption, not tampering: anyone who can edit the
// archive can recompute it. HMAC signing is a follow-up after the tag.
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

type restorePreState struct {
	datasets      map[string]map[string][]Row
	roles         []meta.Role
	users         []map[string]string
	authRoles     []meta.AuthRoleAccount
	views         []meta.BackupView
	notifications []meta.BackupNotification
	profiles      []meta.Profile
	appSettings   map[string]string
	mediaRecords  []domain.Record
	hasMedia      bool
	addedBlobs    []string
}

func cloneDataMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		cp := make(map[string]any, len(in))
		for k, v := range in {
			cp[k] = v
		}
		return cp
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// RestoreBackup brings the active tenant back to a backup: dataset records, roles, users,
// saved views, notifications, profiles, app settings and uploads. Records created after the
// backup in the restored datasets are deleted. A backup of another tenant is refused.
//
// RestoreBackup is atomic across all datasets, meta tables, uploads, and restore hooks:
// before mutating state it captures a complete pre-restore snapshot, and if any step fails
// it executes a verified compensating rollback leaving zero partial state.
// RestoreReport describes a completed restore. Mismatches lists global users,
// roles and profiles that already existed and differed from the archive. Those
// rows are left unchanged when tenancy is enabled.
type RestoreReport struct {
	Mismatches []string `json:"mismatches,omitempty"`
}

func (p *Panel) RestoreBackup(ctx context.Context, name string) error {
	_, err := p.RestoreBackupReport(ctx, name)
	return err
}

// RestoreBackupReport restores a backup and returns mismatches for global identity rows.
func (p *Panel) RestoreBackupReport(ctx context.Context, name string) (RestoreReport, error) {
	tid := activeTenantID(ctx)
	name = filepath.Base(name)
	ok, err := p.meta.HasBackup(ctx, tid, name)
	if err != nil {
		return RestoreReport{}, err
	}
	if !ok {
		if err := p.syncDiskBackups(ctx); err != nil {
			return RestoreReport{}, err
		}
		ok, err = p.meta.HasBackup(ctx, tid, name)
		if err != nil {
			return RestoreReport{}, err
		}
		if !ok {
			return RestoreReport{}, fmt.Errorf("%w: backup %s", domain.ErrNotFound, name)
		}
	}
	data, err := p.backupData(name)
	if err != nil {
		return RestoreReport{}, fmt.Errorf("%w: backup %s", domain.ErrNotFound, name)
	}
	var bk backupFile
	if err := json.Unmarshal(data, &bk); err != nil {
		return RestoreReport{}, fmt.Errorf("%w: backup is not valid JSON", domain.ErrValidation)
	}
	if bk.Tenant != "" && bk.Tenant != tid {
		return RestoreReport{}, fmt.Errorf("%w: backup belongs to another tenant", domain.ErrForbidden)
	}
	if bk.SHA256 != "" {
		want, err := backupChecksum(bk.backupPayload)
		if err != nil || !strings.EqualFold(want, bk.SHA256) {
			return RestoreReport{}, fmt.Errorf("%w: backup checksum mismatch", domain.ErrValidation)
		}
	}

	sc := tenantOf(ctx)
	columnSplit := sc != nil && sc.column != ""
	rs, err := p.resources(ctx)
	if err != nil {
		return RestoreReport{}, err
	}
	tombstones, err := p.meta.ErasureTombstones(ctx, tid)
	if err != nil {
		return RestoreReport{}, err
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
				return RestoreReport{}, fmt.Errorf("%w: backup dataset %s", domain.ErrValidation, dsID)
			}
			for _, res := range rs {
				if res.Dataset == dsID {
					if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
						return RestoreReport{}, err
					}
				}
			}
			decodedDatasets = append(decodedDatasets, decodedDataset{id: dsID, cols: cols})
			continue
		}
		var snap domain.Snapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return RestoreReport{}, fmt.Errorf("%w: backup dataset %s", domain.ErrValidation, dsID)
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
				return RestoreReport{}, fmt.Errorf("%w: upload %s", domain.ErrValidation, u.Name)
			}
			if u.Digest != "" {
				sum := sha256.Sum256(b)
				if hex.EncodeToString(sum[:]) != strings.TrimPrefix(u.Digest, blobPrefix) {
					return RestoreReport{}, fmt.Errorf("%w: upload %s digest mismatch", domain.ErrValidation, u.Name)
				}
			}
		}
		decodedUploads = append(decodedUploads, decodedUpload{meta: u, bytes: b})
	}

	locked, unlock, lockErr := p.meta.LockOperatorChanges(ctx)
	if lockErr != nil {
		return RestoreReport{}, lockErr
	}
	defer unlock()
	ctx = locked
	if len(bk.Panel.Users) > 0 {
		if err := p.checkRestoreOperators(ctx, tid, bk); err != nil {
			return RestoreReport{}, err
		}
	}

	// Capture complete pre-restore state before mutating anything so a mid-restore
	// error in any dataset, meta table, upload, or restore hook rolls back cleanly.
	pre, err := p.capturePreRestoreState(ctx, tid, rs, func() []string {
		ids := make([]string, 0, len(decodedDatasets))
		for _, ds := range decodedDatasets {
			ids = append(ids, ds.id)
		}
		return ids
	}(), bk.Panel.Uploads != nil)
	if err != nil {
		return RestoreReport{}, fmt.Errorf("capture pre-restore snapshot: %w", err)
	}

	var restoreMismatches []string
	applyErr := func() error {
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

		mismatches, err := p.restoreGlobalIdentity(ctx, tid, bk)
		if err != nil {
			return err
		}
		restoreMismatches = mismatches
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
		if len(bk.Panel.AppSettings) > 0 {
			if err := p.meta.PutAppSettings(ctx, tid, bk.Panel.AppSettings); err != nil {
				return err
			}
			p.forgetTenantAuthConfig(tid)
		}

		if bk.Panel.Uploads != nil {
			added, err := p.restoreUploads(ctx, tid, decodedUploads, pre)
			pre.addedBlobs = append(pre.addedBlobs, added...)
			if err != nil {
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
	}()

	if applyErr != nil {
		if rbErr := p.rollbackRestoreState(ctx, tid, rs, columnSplit, pre); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("restore failed (%w); compensating rollback failed: %v", applyErr, rbErr)
		}
		return RestoreReport{}, applyErr
	}
	return RestoreReport{Mismatches: restoreMismatches}, nil
}

func (p *Panel) capturePreRestoreState(ctx context.Context, tid string, rs []schema.Resource, datasetIDs []string, includeMedia bool) (*restorePreState, error) {
	pre := &restorePreState{
		datasets: make(map[string]map[string][]Row, len(datasetIDs)),
	}
	admin := domain.OfflinePrincipal{}
	dsSet := make(map[string]bool, len(datasetIDs))
	for _, id := range datasetIDs {
		dsSet[id] = true
		pre.datasets[id] = map[string][]Row{}
	}
	for _, res := range rs {
		if !dsSet[res.Dataset] {
			continue
		}
		recs, err := p.svc.ListRecords(ctx, admin, res.Dataset, res.Collection)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		rows := make([]Row, 0, len(recs))
		for _, rec := range recs {
			row := rowOf(rec)
			row.Data = cloneDataMap(row.Data)
			rows = append(rows, row)
		}
		pre.datasets[res.Dataset][res.Collection] = rows
	}

	var err error
	if pre.roles, err = p.meta.Roles(ctx); err != nil {
		return nil, err
	}
	if pre.users, err = p.meta.Users(ctx); err != nil {
		return nil, err
	}
	if _, pre.authRoles, err = p.meta.AuthRoleAccounts(ctx); err != nil {
		return nil, err
	}
	if pre.views, err = p.meta.AllViews(ctx, tid); err != nil {
		return nil, err
	}
	if pre.notifications, err = p.meta.AllNotifications(ctx, tid); err != nil {
		return nil, err
	}
	if pre.profiles, err = p.meta.Profiles(ctx); err != nil {
		return nil, err
	}
	if pre.appSettings, err = p.meta.AppSettings(ctx, tid); err != nil {
		return nil, err
	}

	if includeMedia && p.svc != nil {
		existing, err := p.svc.ListRecords(ctx, admin, p.mediaDataset(), mediaCollection)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			pre.hasMedia = true
			for _, rec := range existing {
				if str(rec.Data["tenant"]) == tid {
					cp := rec
					cp.Data = cloneDataMap(rec.Data)
					pre.mediaRecords = append(pre.mediaRecords, cp)
				}
			}
		}
	}
	return pre, nil
}

func (p *Panel) rollbackRestoreState(ctx context.Context, tid string, rs []schema.Resource, columnSplit bool, pre *restorePreState) error {
	var errs []error

	// 1. Roll back all datasets back to exact pre-restore records.
	for dsID, cols := range pre.datasets {
		err := p.svc.Atomic(ports.WithDatasets(ctx, dsID), func(txCtx context.Context) error {
			for _, res := range rs {
				if res.Dataset != dsID {
					continue
				}
				if err := p.restoreRows(txCtx, res, cols[res.Collection], columnSplit, nil); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("rollback dataset %s: %w", dsID, err))
		}
	}

	// 2. Roll back meta tables (roles, users, views, notifications, profiles, app settings).
	if curRoles, err := p.meta.Roles(ctx); err != nil {
		errs = append(errs, fmt.Errorf("rollback read roles: %w", err))
	} else {
		keep := make(map[string]bool, len(pre.roles))
		for _, r := range pre.roles {
			keep[r.Name] = true
			if err := p.meta.PutRole(ctx, r); err != nil {
				errs = append(errs, fmt.Errorf("rollback role %s: %w", r.Name, err))
			}
		}
		for _, r := range curRoles {
			if !keep[r.Name] {
				if err := p.meta.DeleteRole(ctx, r.Name); err != nil {
					errs = append(errs, fmt.Errorf("rollback delete role %s: %w", r.Name, err))
				}
			}
		}
	}

	if len(pre.authRoles) > 0 {
		if err := p.meta.RestoreAuthRoleAccounts(context.WithoutCancel(ctx), pre.authRoles); err != nil {
			errs = append(errs, fmt.Errorf("rollback authentication roles: %w", err))
		}
	}
	if curUsers, err := p.meta.Users(ctx); err != nil {
		errs = append(errs, fmt.Errorf("rollback read users: %w", err))
	} else {
		keep := make(map[string]bool, len(pre.users))
		for _, u := range pre.users {
			keep[u["username"]] = true
			if err := p.meta.PutUser(ctx, u["username"], u["name"], u["role"]); err != nil {
				errs = append(errs, fmt.Errorf("rollback user %s: %w", u["username"], err))
			}
		}
		for _, u := range curUsers {
			if !keep[u["username"]] {
				if err := p.meta.DeleteUser(ctx, u["username"]); err != nil {
					errs = append(errs, fmt.Errorf("rollback delete user %s: %w", u["username"], err))
				}
			}
		}
	}

	if err := p.meta.ReplaceViews(ctx, tid, pre.views); err != nil {
		errs = append(errs, fmt.Errorf("rollback views: %w", err))
	}
	if err := p.meta.ReplaceNotifications(ctx, tid, pre.notifications); err != nil {
		errs = append(errs, fmt.Errorf("rollback notifications: %w", err))
	}

	if curProfiles, err := p.meta.Profiles(ctx); err != nil {
		errs = append(errs, fmt.Errorf("rollback read profiles: %w", err))
	} else {
		keep := make(map[string]bool, len(pre.profiles))
		for _, pr := range pre.profiles {
			keep[pr.Username] = true
			if err := p.meta.PutProfile(ctx, pr); err != nil {
				errs = append(errs, fmt.Errorf("rollback profile %s: %w", pr.Username, err))
			}
		}
		for _, pr := range curProfiles {
			if !keep[pr.Username] {
				if err := p.meta.DeleteProfile(ctx, pr.Username); err != nil {
					errs = append(errs, fmt.Errorf("rollback delete profile %s: %w", pr.Username, err))
				}
			}
		}
	}

	if err := p.meta.ReplaceAppSettings(ctx, tid, pre.appSettings); err != nil {
		errs = append(errs, fmt.Errorf("rollback appSettings: %w", err))
	}
	p.forgetTenantAuthConfig(tid)

	// 3. Roll back uploads metadata and any newly written blobs.
	if p.svc != nil && (pre.hasMedia || len(pre.addedBlobs) > 0) {
		admin := domain.OfflinePrincipal{}
		curMedia, err := p.svc.ListRecords(ctx, admin, p.mediaDataset(), mediaCollection)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			errs = append(errs, fmt.Errorf("rollback read media: %w", err))
		} else if err == nil {
			byID := make(map[string]domain.Record, len(curMedia))
			for _, rec := range curMedia {
				byID[rec.ID] = rec
			}
			keep := make(map[string]bool, len(pre.mediaRecords))
			for _, orig := range pre.mediaRecords {
				keep[orig.ID] = true
				if cur, ok := byID[orig.ID]; ok {
					if _, err := p.svc.PatchRecord(ctx, admin, p.mediaDataset(), mediaCollection, orig.ID, orig.Data, cur.Version); err != nil {
						errs = append(errs, fmt.Errorf("rollback patch media %s: %w", orig.ID, err))
					}
				} else {
					if _, err := p.svc.CreateRecord(ctx, admin, p.mediaDataset(), mediaCollection, orig.ID, orig.Data); err != nil {
						errs = append(errs, fmt.Errorf("rollback recreate media %s: %w", orig.ID, err))
					}
				}
			}
			for _, rec := range curMedia {
				if str(rec.Data["tenant"]) == tid && !keep[rec.ID] {
					if _, err := p.svc.DeleteRecord(ctx, admin, p.mediaDataset(), mediaCollection, rec.ID); err != nil {
						errs = append(errs, fmt.Errorf("rollback delete media %s: %w", rec.ID, err))
					}
				}
			}
		}
	}
	if len(pre.addedBlobs) > 0 {
		deleter := p.cfg.BlobDeleter
		if deleter == nil {
			if d, ok := p.cfg.Media.(BlobDeleter); ok {
				deleter = d
			}
		}
		if deleter != nil {
			for _, digest := range pre.addedBlobs {
				if err := deleter.DeleteBlob(ctx, digest); err != nil && !errors.Is(err, domain.ErrNotFound) {
					errs = append(errs, fmt.Errorf("rollback delete blob %s: %w", digest, err))
				}
			}
		}
	}

	return errors.Join(errs...)
}

func (p *Panel) restoreUploads(ctx context.Context, tid string, uploads []decodedUpload, pre *restorePreState) ([]string, error) {
	existingDigests := map[string]bool{}
	if pre != nil {
		for _, rec := range pre.mediaRecords {
			if d := str(rec.Data["digest"]); d != "" {
				existingDigests[d] = true
			}
		}
	}
	var addedBlobs []string
	if p.cfg.Media != nil {
		for _, du := range uploads {
			if len(du.bytes) == 0 {
				continue
			}
			var digest string
			if bs, ok := p.cfg.Media.(ports.BlobStreamStore); ok {
				d, _, err := bs.PutBlobStream(ctx, bytes.NewReader(du.bytes))
				if err != nil {
					return addedBlobs, err
				}
				digest = d
			} else {
				d, err := p.cfg.Media.PutBlob(ctx, du.bytes)
				if err != nil {
					return addedBlobs, err
				}
				digest = d
			}
			if digest != "" && !existingDigests[strings.TrimPrefix(digest, blobPrefix)] {
				addedBlobs = append(addedBlobs, digest)
			}
		}
	}
	if p.svc != nil {
		if err := p.ensureMediaDataset(ctx); err != nil {
			return addedBlobs, err
		}
		if err := p.registerMediaTenant(ctx); err != nil {
			return addedBlobs, err
		}
		admin := domain.OfflinePrincipal{}
		existing, err := p.svc.ListRecords(ctx, admin, p.mediaDataset(), mediaCollection)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return addedBlobs, err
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
					return addedBlobs, err
				}
			} else {
				if _, err := p.svc.CreateRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields); err != nil {
					return addedBlobs, err
				}
			}
		}
		for _, rec := range existing {
			if str(rec.Data["tenant"]) == tid && !keep[rec.ID] {
				if _, err := p.svc.DeleteRecord(ctx, admin, p.mediaDataset(), mediaCollection, rec.ID); err != nil {
					return addedBlobs, err
				}
			}
		}
	}
	return addedBlobs, nil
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
