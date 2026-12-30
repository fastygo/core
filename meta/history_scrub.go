package meta

import (
	"context"
	"time"
)

// HistoryRow is a stored history row with its resource, used by the PII scrub.
type HistoryRow struct {
	ID         int64
	Dataset    string
	Collection string
	Before     string
	After      string
}

const historyPIIScrub = "record_history_pii_scrub_v1"

// HistoryPIIScrubbed reports whether the default PII scrub of record history already ran.
func (s *Store) HistoryPIIScrubbed(ctx context.Context) (bool, error) {
	return s.HistoryPIIScrubbedKey(ctx, historyPIIScrub)
}

// MarkHistoryPIIScrubbed records that the default PII scrub of record history ran.
func (s *Store) MarkHistoryPIIScrubbed(ctx context.Context) error {
	return s.MarkHistoryPIIScrubbedKey(ctx, historyPIIScrub)
}

// HistoryPIIScrubbedKey reports whether a keyed history PII scrub migration already ran.
func (s *Store) HistoryPIIScrubbedKey(ctx context.Context, key string) (bool, error) {
	if _, err := s.exec(ctx, "CREATE TABLE IF NOT EXISTS meta_migrations (name TEXT PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return false, err
	}
	var n int
	err := s.queryRow(ctx, "SELECT COUNT(*) FROM meta_migrations WHERE name = ?", key).Scan(&n)
	return n > 0, err
}

// MarkHistoryPIIScrubbedKey records that a keyed history PII scrub migration ran.
func (s *Store) MarkHistoryPIIScrubbedKey(ctx context.Context, key string) error {
	if _, err := s.exec(ctx, "CREATE TABLE IF NOT EXISTS meta_migrations (name TEXT PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	_, err := s.exec(ctx, "INSERT INTO meta_migrations (name, applied_at) VALUES (?, ?) ON CONFLICT (name) DO NOTHING", key, time.Now().Unix())
	return err
}

// AllHistoryRows lists every history row.
func (s *Store) AllHistoryRows(ctx context.Context) ([]HistoryRow, error) {
	rows, err := s.query(ctx, "SELECT id, dataset, collection, before_data, after_data FROM record_history ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryRow{}
	for rows.Next() {
		var h HistoryRow
		if err := rows.Scan(&h.ID, &h.Dataset, &h.Collection, &h.Before, &h.After); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// UpdateHistoryData replaces the before/after payloads of one history row.
func (s *Store) UpdateHistoryData(ctx context.Context, id int64, before, after string) error {
	_, err := s.exec(ctx, "UPDATE record_history SET before_data = ?, after_data = ? WHERE id = ?", before, after, id)
	return err
}
