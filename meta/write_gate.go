package meta

import (
	"context"
	"database/sql"
	"sync"
)

// WriteGate admits a database write. It is the same shape as sqlstore.WriteGate,
// declared here so meta does not depend on the concrete sqlstore package.
// *sqlstore.PauseGate satisfies it.
type WriteGate interface {
	Enter(ctx context.Context) (release func(), err error)
}

// SetWriteGate sets the gate used by later writes, including migrations that
// run after the gate is installed. A nil gate leaves writes ungated.
func (s *Store) SetWriteGate(gate WriteGate) {
	s.gate = gate
}

func (s *Store) enterWrite(ctx context.Context) (func(), error) {
	if s.gate == nil {
		return func() {}, nil
	}
	release, err := s.gate.Enter(ctx)
	if err != nil {
		if release != nil {
			release()
		}
		return nil, err
	}
	if release == nil {
		release = func() {}
	}
	var once sync.Once
	return func() { once.Do(release) }, nil
}

func (s *Store) execDB(ctx context.Context, db *sql.DB, query string, args ...any) (sql.Result, error) {
	release, err := s.enterWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return db.ExecContext(ctx, query, args...)
}
