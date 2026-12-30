package meta

import (
	"context"
	"time"
)

// ErasureTombstone records that a record was permanently erased so a backup restore
// cannot bring it back. It holds no PII and is never exported in backups.
type ErasureTombstone struct {
	TenantID   string    `json:"-"`
	Dataset    string    `json:"dataset"`
	Collection string    `json:"collection,omitempty"`
	RecordID   string    `json:"id"`
	ErasedAt   time.Time `json:"erasedAt"`
}

// PutErasureTombstone records a permanent erasure for a record.
func (s *Store) PutErasureTombstone(ctx context.Context, tenantID, dataset, collection, recordID string) error {
	_, err := s.exec(ctx, `INSERT INTO erasure_tombstones (tenant_id, dataset, collection, record_id, erased_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (tenant_id, dataset, collection, record_id) DO UPDATE SET erased_at = excluded.erased_at`,
		normTenant(tenantID), dataset, collection, recordID, time.Now().Unix())
	return err
}

// ErasureTombstones lists all permanent erasure tombstones for a tenant.
func (s *Store) ErasureTombstones(ctx context.Context, tenantID string) ([]ErasureTombstone, error) {
	tid := normTenant(tenantID)
	rows, err := s.query(ctx, `SELECT dataset, collection, record_id, erased_at FROM erasure_tombstones WHERE tenant_id = ? ORDER BY erased_at, dataset, collection, record_id`, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErasureTombstone{}
	for rows.Next() {
		var t ErasureTombstone
		var at int64
		if err := rows.Scan(&t.Dataset, &t.Collection, &t.RecordID, &at); err != nil {
			return nil, err
		}
		t.TenantID = tid
		t.ErasedAt = time.Unix(at, 0).UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteHistoryForRecord removes all history entries for one record in a tenant.
// When collection is empty, entries across all collections in the dataset with that record ID are removed.
func (s *Store) DeleteHistoryForRecord(ctx context.Context, tenantID, dataset, collection, recordID string) error {
	tid := normTenant(tenantID)
	if collection == "" {
		_, err := s.exec(ctx, `DELETE FROM record_history WHERE tenant_id = ? AND dataset = ? AND record_id = ?`, tid, dataset, recordID)
		return err
	}
	_, err := s.exec(ctx, `DELETE FROM record_history WHERE tenant_id = ? AND dataset = ? AND collection = ? AND record_id = ?`, tid, dataset, collection, recordID)
	return err
}
