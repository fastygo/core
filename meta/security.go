package meta

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SessionSecurity is the persisted idle and password-confirmation state of a session.
type SessionSecurity struct {
	LastSeen       time.Time
	ConfirmedUntil time.Time
	ConfirmedOwner string
}

// SecurityState loads the idle and confirmation state of a session.
// Sessions created before this table existed use their creation time as last activity.
func (s *Store) SecurityState(ctx context.Context, hash string) (SessionSecurity, error) {
	var last, confirmed, created sql.NullInt64
	var owner sql.NullString
	err := s.queryRow(ctx, "SELECT x.last_seen, x.confirmed_until, x.confirmed_owner, ss.created_at FROM sessions ss LEFT JOIN session_security x ON x.token_hash = ss.token_hash WHERE ss.token_hash = ?", hash).
		Scan(&last, &confirmed, &owner, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionSecurity{}, ErrNotFound
	}
	if err != nil {
		return SessionSecurity{}, err
	}
	out := SessionSecurity{LastSeen: time.Unix(created.Int64, 0), ConfirmedOwner: owner.String}
	if last.Valid {
		out.LastSeen = time.UnixMilli(last.Int64)
	}
	if confirmed.Valid && confirmed.Int64 != 0 {
		out.ConfirmedUntil = time.UnixMilli(confirmed.Int64)
	}
	return out, nil
}

// TouchSession records activity unless the session was idle for timeout or longer.
// An idle session is deleted and ErrNotFound is returned.
func (s *Store) TouchSession(ctx context.Context, hash string, now time.Time, timeout time.Duration) error {
	st, err := s.SecurityState(ctx, hash)
	if err != nil {
		return err
	}
	cutoff := now.Add(-timeout).UnixMilli()
	expire := func() error {
		if _, err := s.exec(ctx, "DELETE FROM sessions WHERE token_hash = ? AND ((EXISTS (SELECT 1 FROM session_security x WHERE x.token_hash = "+s.prefix+"sessions.token_hash AND x.last_seen <= ?)) OR (NOT EXISTS (SELECT 1 FROM session_security x WHERE x.token_hash = "+s.prefix+"sessions.token_hash) AND CAST("+s.prefix+"sessions.created_at AS BIGINT) * 1000 <= ?))", hash, cutoff, cutoff); err != nil {
			return err
		}
		if _, err := s.exec(ctx, "DELETE FROM session_security WHERE token_hash = ? AND NOT EXISTS (SELECT 1 FROM sessions WHERE token_hash = ?)", hash, hash); err != nil {
			return err
		}
		return ErrNotFound
	}
	if st.LastSeen.UnixMilli() <= cutoff {
		return expire()
	}
	res, err := s.exec(ctx, "INSERT INTO session_security (token_hash, last_seen, confirmed_until, confirmed_owner) VALUES (?, ?, 0, '') ON CONFLICT (token_hash) DO UPDATE SET last_seen = excluded.last_seen WHERE "+s.prefix+"session_security.last_seen > ?",
		hash, now.UnixMilli(), cutoff)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return expire()
	}
	return nil
}

// StartSessionSecurity initializes activity tracking for a new session.
func (s *Store) StartSessionSecurity(ctx context.Context, hash string, now time.Time) error {
	_, err := s.exec(ctx, "INSERT INTO session_security (token_hash, last_seen, confirmed_until, confirmed_owner) VALUES (?, ?, 0, '') ON CONFLICT (token_hash) DO NOTHING", hash, now.UnixMilli())
	return err
}

// SetConfirmation stores or clears the password confirmation of a session.
func (s *Store) SetConfirmation(ctx context.Context, hash, owner string, until time.Time) error {
	var exp int64
	if !until.IsZero() {
		exp = until.UnixMilli()
	}
	st, err := s.SecurityState(ctx, hash)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "INSERT INTO session_security (token_hash, last_seen, confirmed_until, confirmed_owner) VALUES (?, ?, ?, ?) ON CONFLICT (token_hash) DO UPDATE SET confirmed_until = excluded.confirmed_until, confirmed_owner = excluded.confirmed_owner",
		hash, st.LastSeen.UnixMilli(), exp, owner)
	return err
}

// ReserveConfirmationAttempt atomically counts a confirmation attempt for a user.
// It is independent of the sign-in rate limit and survives restarts.
func (s *Store) ReserveConfirmationAttempt(ctx context.Context, username string, now time.Time, limit int, window time.Duration) (bool, time.Duration, error) {
	cutoff := now.Add(-window).UnixMilli()
	var attempts, start int64
	err := s.queryRow(ctx, "INSERT INTO confirmation_attempts (username, attempts, window_start) VALUES (?, 1, ?) ON CONFLICT (username) DO UPDATE SET attempts = CASE WHEN "+s.prefix+"confirmation_attempts.window_start <= ? THEN 1 ELSE "+s.prefix+"confirmation_attempts.attempts + 1 END, window_start = CASE WHEN "+s.prefix+"confirmation_attempts.window_start <= ? THEN excluded.window_start ELSE "+s.prefix+"confirmation_attempts.window_start END RETURNING attempts, window_start",
		username, now.UnixMilli(), cutoff, cutoff).Scan(&attempts, &start)
	if err != nil {
		return false, 0, err
	}
	if int(attempts) > limit {
		wait := time.UnixMilli(start).Add(window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait, nil
	}
	return true, 0, nil
}

// ClearConfirmationAttempts resets the confirmation attempts of a user after success.
func (s *Store) ClearConfirmationAttempts(ctx context.Context, username string) error {
	_, err := s.exec(ctx, "DELETE FROM confirmation_attempts WHERE username = ?", username)
	return err
}

// SecurityOwner identifies the person and impersonation state a confirmation belongs to.
func SecurityOwner(x Session) string {
	return x.UserID + "|" + x.Username + "|" + x.Impersonator
}

func (s *Store) clearChangedConfirmation(ctx context.Context, x Session) error {
	_, err := s.exec(ctx, "UPDATE session_security SET confirmed_until = 0, confirmed_owner = '' WHERE token_hash = ? AND confirmed_owner <> ? AND confirmed_owner <> ''", x.TokenHash, SecurityOwner(x))
	return err
}
