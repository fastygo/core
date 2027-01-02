package panel

import (
	"context"
	"time"

	"go.laravel.com/session"
)

type sessionRowState struct {
	payload []byte
	version int64
	live    bool
	exists  bool
}

func (t *sqlTx) row(ctx context.Context, table, id string, idleSince time.Time) (sessionRowState, error) {
	type stored struct {
		Payload      string
		Version      int64
		LastActivity time.Time
	}
	rows, err := t.tx.Select[stored](ctx, "SELECT payload, version, last_activity FROM "+table+" WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return sessionRowState{}, err
	}
	return sessionRowState{payload: []byte(rows[0].Payload), version: rows[0].Version, exists: true, live: !rows[0].LastActivity.Before(idleSince)}, nil
}

// deferDestroy records that id is being rotated without deleting the row yet.
// The row stays readable until rotate commits, so a concurrent logout still
// loads the session and can end it.
func (s *sqlSessions) deferDestroy(ctx context.Context, id string) (plainMissing bool, err error) {
	if err := s.init(ctx); err != nil {
		return false, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.rollback(ctx)
	row, err := tx.row(ctx, s.table, id, s.idleSince(ctx))
	if err != nil {
		return false, err
	}
	line, err := tx.lineage(ctx, id)
	if err != nil {
		return false, err
	}
	if !row.exists || !row.live || (line != nil && line.Ended != 0) {
		if err := tx.endLineage(ctx, s.table, id, line); err != nil {
			return false, err
		}
		return true, tx.commit(ctx)
	}
	user := ""
	if line != nil && line.UserID.Valid {
		user = line.UserID.String
	}
	if err := tx.putLineage(ctx, id, "", user, false, true); err != nil {
		return false, err
	}
	return false, tx.commit(ctx)
}

func (t *sqlTx) endLineage(ctx context.Context, table, id string, line *lineageRow) error {
	if line != nil && line.Successor.Valid && line.Successor.String != "" {
		if _, err := t.tx.Exec(ctx, "DELETE FROM "+table+" WHERE id = ?", line.Successor.String); err != nil {
			return err
		}
	}
	user := ""
	if line != nil && line.UserID.Valid {
		user = line.UserID.String
	}
	if _, err := t.tx.Exec(ctx, "DELETE FROM "+table+" WHERE id = ?", id); err != nil {
		return err
	}
	return t.putLineage(ctx, id, "", user, true, false)
}

// destroy ends id. If id was rotated, its successor is deleted too.
func (s *sqlSessions) destroy(ctx context.Context, id string) error {
	if err := s.init(ctx); err != nil {
		return err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.rollback(ctx)
	line, err := tx.lineage(ctx, id)
	if err != nil {
		return err
	}
	if err := tx.endLineage(ctx, s.table, id, line); err != nil {
		return err
	}
	return tx.commit(ctx)
}

// rotate replaces oldID with newID in one transaction. It returns false when
// the old session was ended, expired, or already rotated by someone else.
func (s *sqlSessions) rotate(ctx context.Context, oldID, newID string, payload []byte, write session.Write, logout bool) (bool, error) {
	if err := s.init(ctx); err != nil {
		return false, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.rollback(ctx)
	line, err := tx.lineage(ctx, oldID)
	if err != nil {
		return false, err
	}
	row, err := tx.row(ctx, s.table, oldID, s.idleSince(ctx))
	if err != nil {
		return false, err
	}
	if line != nil && line.Ended != 0 {
		return false, tx.commit(ctx)
	}
	if logout {
		if err := tx.endLineage(ctx, s.table, oldID, line); err != nil {
			return false, err
		}
		if err := tx.insert(ctx, s.table, newID, payload, write); err != nil {
			return false, err
		}
		return true, tx.commit(ctx)
	}
	if !row.exists || !row.live {
		// The deferred row disappeared, so another request ended it.
		if err := tx.endLineage(ctx, s.table, oldID, line); err != nil {
			return false, err
		}
		return false, tx.commit(ctx)
	}
	if line != nil && line.Successor.Valid && line.Successor.String != "" {
		return false, tx.commit(ctx)
	}
	if _, err := tx.tx.Exec(ctx, "DELETE FROM "+s.table+" WHERE id = ?", oldID); err != nil {
		return false, err
	}
	if err := tx.insert(ctx, s.table, newID, payload, write); err != nil {
		return false, err
	}
	user := write.UserID
	if err := tx.putLineage(ctx, oldID, newID, user, false, false); err != nil {
		return false, err
	}
	return true, tx.commit(ctx)
}

func (t *sqlTx) insert(ctx context.Context, table, id string, payload []byte, write session.Write) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO "+table+" (id, user_id, ip_address, user_agent, payload, last_activity, version) VALUES (?, ?, ?, ?, ?, ?, 1) ON CONFLICT (id) DO UPDATE SET user_id = excluded.user_id, ip_address = excluded.ip_address, user_agent = excluded.user_agent, payload = excluded.payload, last_activity = excluded.last_activity, version = "+table+".version + 1",
		id, nullableString(write.UserID), nullableString(write.IP), nullableString(write.UserAgent), string(payload), time.Now())
	return err
}

// endCookie ends the lineage of a cookie session that this request did not load.
func (s *sqlSessions) endCookie(ctx context.Context, cookieID string) error {
	if cookieID == "" {
		return nil
	}
	return s.destroy(ctx, cookieID)
}

func (s *sqlSessions) destroyOthers(ctx context.Context, userID, except string, keep string) error {
	if err := s.init(ctx); err != nil {
		return err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.rollback(ctx)
	type idRow struct{ ID string }
	found, err := tx.tx.Select[idRow](ctx, "SELECT id FROM "+s.table+" WHERE user_id = ? AND id <> ?", userID, except)
	if err != nil {
		return err
	}
	var ids []string
	for _, row := range found {
		if row.ID != keep {
			ids = append(ids, row.ID)
		}
	}
	for _, id := range ids {
		line, err := tx.lineage(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.endLineage(ctx, s.table, id, line); err != nil {
			return err
		}
	}
	type oldRow struct{ OldID string }
	pending, err := tx.tx.Select[oldRow](ctx, "SELECT old_id FROM panel_session_lineage WHERE user_id = ? AND ended = 0 AND old_id <> ?", userID, keep)
	if err != nil {
		return err
	}
	var olds []string
	for _, row := range pending {
		if row.OldID != except {
			olds = append(olds, row.OldID)
		}
	}
	for _, id := range olds {
		line, err := tx.lineage(ctx, id)
		if err != nil {
			return err
		}
		// The successor of an earlier rotation is the session this request
		// keeps: either the ID it is rotating away from (keep) or the ID it
		// rotated to (except). Ending that lineage must not delete it.
		if line != nil && line.Successor.Valid && (line.Successor.String == except || (keep != "" && line.Successor.String == keep)) {
			continue
		}
		if err := tx.endLineage(ctx, s.table, id, line); err != nil {
			return err
		}
	}
	return tx.commit(ctx)
}

type casResult struct {
	payload []byte
	version int64
	missing bool
}

func (s *sqlSessions) readVersion(ctx context.Context, id string) (casResult, error) {
	if err := s.init(ctx); err != nil {
		return casResult{}, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return casResult{}, err
	}
	defer tx.rollback(ctx)
	row, err := tx.row(ctx, s.table, id, s.idleSince(ctx))
	if err != nil {
		return casResult{}, err
	}
	if !row.exists || !row.live {
		return casResult{missing: true}, tx.commit(ctx)
	}
	return casResult{payload: row.payload, version: row.version}, tx.commit(ctx)
}

func (s *sqlSessions) cas(ctx context.Context, id string, version int64, payload []byte, write session.Write) (bool, error) {
	res, err := s.conn.Exec(ctx, "UPDATE "+s.table+" SET payload = ?, last_activity = ?, ip_address = ?, user_agent = ?, user_id = ?, version = version + 1 WHERE id = ? AND version = ? AND last_activity >= ?",
		string(payload), time.Now(), nullableString(write.IP), nullableString(write.UserAgent), nullableString(write.UserID), id, version, s.idleSince(ctx))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
