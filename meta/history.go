package meta

import (
	"context"
	"encoding/json"
	"time"
)

// HistoryEntry is one before/after change of a record.
type HistoryEntry struct {
	ID     int64          `json:"id"`
	At     time.Time      `json:"at"`
	Actor  string         `json:"actor"`
	Action string         `json:"action"`
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
}

// AddHistory stores a before/after change.
func (s *Store) AddHistory(ctx context.Context, tenantID, actor, dataset, collection, recordID, action string, before, after map[string]any) error {
	enc := func(m map[string]any) string {
		if m == nil {
			return ""
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	_, err := s.exec(ctx, `INSERT INTO record_history (tenant_id, at, actor, dataset, collection, record_id, action, before_data, after_data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, normTenant(tenantID), time.Now().Unix(), actor, dataset, collection, recordID, action, enc(before), enc(after))
	return err
}

// History lists changes of one record, newest first.
func (s *Store) History(ctx context.Context, tenantID, dataset, collection, recordID string, limit int) ([]HistoryEntry, error) {
	rows, err := s.query(ctx, `SELECT id, at, actor, action, before_data, after_data FROM record_history
		WHERE tenant_id = ? AND dataset = ? AND collection = ? AND record_id = ? ORDER BY id DESC LIMIT ?`, normTenant(tenantID), dataset, collection, recordID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var e HistoryEntry
		var at int64
		var before, after string
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.Action, &before, &after); err != nil {
			return nil, err
		}
		e.At = time.Unix(at, 0).UTC()
		if before != "" {
			_ = json.Unmarshal([]byte(before), &e.Before)
		}
		if after != "" {
			_ = json.Unmarshal([]byte(after), &e.After)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
