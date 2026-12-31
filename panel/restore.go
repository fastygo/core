package panel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

type backupFile struct {
	Tenant   string                     `json:"tenant"`
	Datasets map[string]json.RawMessage `json:"datasets"`
	Panel    struct {
		Roles         []meta.Role               `json:"roles"`
		Users         []map[string]string       `json:"users"`
		Uploads       []backupUpload            `json:"uploads"`
		Views         []meta.BackupView         `json:"views"`
		Notifications []meta.BackupNotification `json:"notifications"`
		Profiles      []meta.Profile            `json:"profiles"`
	} `json:"panel"`
}

type backupUpload struct {
	Digest     string `json:"digest"`
	Name       string `json:"name"`
	MIME       string `json:"mime"`
	Image      bool   `json:"image"`
	Size       int    `json:"size"`
	UploadedBy string `json:"uploadedBy"`
	Data       string `json:"data"`
}

// RestoreBackup brings the active tenant back to a backup: dataset records, roles, users,
// saved views, notifications, profiles and uploads. Records created after the backup in the
// restored datasets are deleted. A backup of another tenant is refused.
func (p *Panel) RestoreBackup(ctx context.Context, name string) error {
	tid := activeTenantID(ctx)
	name = filepath.Base(name)
	if ok, err := p.meta.HasBackup(ctx, tid, name); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: backup %s", domain.ErrNotFound, name)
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
	// Check every collection before writing anything, so a refused restore changes no records.
	if columnSplit {
		for _, res := range rs {
			if _, ok := bk.Datasets[res.Dataset]; ok {
				if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
					return err
				}
			}
		}
	}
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
				if res.Dataset != dsID {
					continue
				}
				if err := p.restoreRows(ctx, res, cols[res.Collection], true, isErased); err != nil {
					return err
				}
			}
			continue
		}
		var snap domain.Snapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return fmt.Errorf("%w: backup dataset %s", domain.ErrValidation, dsID)
		}
		if snap.DatasetID == "" {
			snap.DatasetID = dsID
		}
		for _, res := range rs {
			if res.Dataset != dsID {
				continue
			}
			rows := []Row{}
			for _, rec := range snap.Collections[res.Collection] {
				rows = append(rows, rowOf(rec))
			}
			if err := p.restoreRows(ctx, res, rows, false, isErased); err != nil {
				return err
			}
		}
		continue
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
	for _, u := range bk.Panel.Uploads {
		if u.Data != "" && p.cfg.Media != nil {
			b, err := base64.StdEncoding.DecodeString(u.Data)
			if err != nil {
				return fmt.Errorf("%w: upload %s", domain.ErrValidation, u.Name)
			}
			if _, err := p.cfg.Media.PutBlob(ctx, b); err != nil {
				return err
			}
		}
		if err := p.meta.PutUploadMeta(ctx, meta.UploadMeta{TenantID: tid, Digest: u.Digest, Name: u.Name, MIME: u.MIME, Image: u.Image, Size: u.Size, UploadedBy: u.UploadedBy}); err != nil {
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
