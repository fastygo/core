package panel

import (
	"context"
	"sync"
	"sync/atomic"

	"go.laravel.com/session"
)

// SessionRotateTestHook pauses a session rotation in tests. phase is
// "after-destroy" or "before-write".
var SessionRotateTestHook atomic.Pointer[func(phase, oldID, newID string)]

type rotateHook struct{}

var sessionRotateTestHook rotateHook

func (rotateHook) call(phase, oldID, newID string) {
	if fn := SessionRotateTestHook.Load(); fn != nil && *fn != nil {
		(*fn)(phase, oldID, newID)
	}
}

type memoryLineage struct {
	mu   sync.Mutex
	rows map[string]lineageRow
}

func newMemoryLineage() *memoryLineage {
	return &memoryLineage{rows: map[string]lineageRow{}}
}

func (s *mergingSessionStore) deferDestroy(ctx context.Context, id, user string) error {
	if s.sql != nil {
		missing, err := s.sql.deferDestroy(ctx, id)
		if missing {
			// The row is gone or expired. Keep the deferred marker so the
			// replacement write is dropped.
		}
		return err
	}
	s.memoryOnce.Do(func() {
		if s.memory == nil {
			s.memory = newMemoryLineage()
		}
	})
	s.memory.mu.Lock()
	defer s.memory.mu.Unlock()
	row := s.memory.rows[id]
	if row.Ended != 0 {
		return nil
	}
	row.Pending = 1
	if user != "" {
		row.UserID.String = user
		row.UserID.Valid = true
	}
	s.memory.rows[id] = row
	return nil
}

func (s *mergingSessionStore) endLineage(ctx context.Context, id string) error {
	if s.sql != nil {
		return s.sql.destroy(ctx, id)
	}
	s.memoryOnce.Do(func() {
		if s.memory == nil {
			s.memory = newMemoryLineage()
		}
	})
	s.memory.mu.Lock()
	row := s.memory.rows[id]
	successor := ""
	if row.Successor.Valid {
		successor = row.Successor.String
	}
	row.Ended = 1
	row.Pending = 0
	row.Successor.Valid = false
	s.memory.rows[id] = row
	s.memory.mu.Unlock()
	if successor != "" {
		if err := s.Store.Destroy(ctx, successor); err != nil {
			return err
		}
	}
	return s.Store.Destroy(ctx, id)
}

func (s *mergingSessionStore) rotate(ctx context.Context, oldID, newID string, payload []byte, write session.Write, logout bool) (bool, error) {
	if s.sql != nil {
		return s.sql.rotate(ctx, oldID, newID, payload, write, logout)
	}
	s.memoryOnce.Do(func() {
		if s.memory == nil {
			s.memory = newMemoryLineage()
		}
	})
	s.memory.mu.Lock()
	defer s.memory.mu.Unlock()
	row := s.memory.rows[oldID]
	if row.Ended != 0 {
		return false, nil
	}
	if logout {
		successor := ""
		if row.Successor.Valid {
			successor = row.Successor.String
		}
		row.Ended = 1
		row.Pending = 0
		row.Successor.Valid = false
		s.memory.rows[oldID] = row
		if successor != "" {
			_ = s.Store.Destroy(ctx, successor)
		}
		_ = s.Store.Destroy(ctx, oldID)
		return true, s.Store.Write(ctx, newID, payload, write)
	}
	latest, err := s.Store.Read(ctx, oldID)
	if err != nil {
		return false, err
	}
	if latest == nil {
		row.Ended = 1
		s.memory.rows[oldID] = row
		return false, nil
	}
	if row.Successor.Valid && row.Successor.String != "" {
		return false, nil
	}
	if err := s.Store.Destroy(ctx, oldID); err != nil {
		return false, err
	}
	if err := s.Store.Write(ctx, newID, payload, write); err != nil {
		return false, err
	}
	row.Successor.String = newID
	row.Successor.Valid = true
	row.Pending = 0
	if write.UserID != "" {
		row.UserID.String = write.UserID
		row.UserID.Valid = true
	}
	s.memory.rows[oldID] = row
	return true, nil
}
