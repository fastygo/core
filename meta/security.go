package meta

import (
	"time"

	"go.laravel.com/session"
)

const idleLastSeenKey = "panel.last_seen"

// TouchIdle records now as the last panel activity timestamp in the Laravel Go session.
func TouchIdle(s *session.Session, now time.Time) {
	if s == nil {
		return
	}
	s.Put(idleLastSeenKey, now.UTC().UnixMilli())
}

// CheckIdle verifies that the Laravel Go session has not been idle for timeout or longer.
// When active, it refreshes the last-seen timestamp and returns true.
// When idle timeout is exceeded, it returns false so the caller can log the user out
// (including clearing any remember-me cookie).
func CheckIdle(s *session.Session, now time.Time, timeout time.Duration) bool {
	if s == nil {
		return false
	}
	if timeout <= 0 {
		TouchIdle(s, now)
		return true
	}
	lastMs, ok := s.Value[int64](idleLastSeenKey)
	if !ok {
		// Try float64 in case JSON session serialization decoded an integer as float64.
		if f, fok := s.Value[float64](idleLastSeenKey); fok {
			lastMs, ok = int64(f), true
		}
	}
	if ok && lastMs > 0 {
		if now.UTC().Sub(time.UnixMilli(lastMs).UTC()) >= timeout {
			return false
		}
	}
	TouchIdle(s, now)
	return true
}

// SecurityOwner identifies who is at the keyboard for a session (the impersonator if impersonating).
func SecurityOwner(s Session) string {
	if s.Impersonator != "" {
		return s.Impersonator
	}
	return s.Username
}
