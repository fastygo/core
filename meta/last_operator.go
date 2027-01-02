package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// ErrLastOperator is returned when a change would remove the last platform operator.
var ErrLastOperator = errors.New("Cannot remove the ops role from the last platform operator. Grant ops to another user first.")

// AuthRoleAccount is the authentication account information needed to resolve roles.
type AuthRoleAccount struct {
	ID       string
	Username string
	Email    string
	Role     string
}

// AuthRoleReader lists authentication accounts without requiring encrypted fields.
type AuthRoleReader func(context.Context) ([]AuthRoleAccount, error)

// SetAuthRoleReader connects the panel store to the authentication accounts.
func (s *Store) SetAuthRoleReader(fn AuthRoleReader) {
	s.authRoles = fn
}

// OperatorState is a snapshot of role assignments that can be changed in memory
// to validate an operation before writing anything.
type OperatorState struct {
	panel    map[string]string
	auth     []AuthRoleAccount
	withAuth bool
}

func (o *OperatorState) PanelRole(username string) (string, bool) {
	r, ok := o.panel[username]
	return r, ok
}

func (o *OperatorState) SetPanelUser(username, role string) {
	o.panel[username] = role
}

func (o *OperatorState) AuthAccounts() []AuthRoleAccount {
	return slices.Clone(o.auth)
}

func (o *OperatorState) SetAuthAccounts(accounts []AuthRoleAccount) {
	o.auth = slices.Clone(accounts)
}

// Count returns the number of accounts that hold the ops role.
func (o *OperatorState) Count() int {
	n := 0
	if !o.withAuth {
		for _, role := range o.panel {
			if slices.Contains(SplitRoles(role), "ops") {
				n++
			}
		}
		return n
	}
	for _, a := range o.auth {
		role := a.Role
		if assigned := o.panel[a.Username]; assigned != "" {
			role = assigned
		}
		if slices.Contains(SplitRoles(role), "ops") {
			n++
		}
	}
	return n
}

// CheckOperatorChange refuses a change that takes the installation from at least
// one platform operator to none. fallback is used by panels without an appkit runtime.
func (s *Store) CheckOperatorChange(ctx context.Context, fallback AuthRoleReader, edit func(*OperatorState)) error {
	users, err := s.Users(ctx)
	if err != nil {
		return err
	}
	o := &OperatorState{panel: make(map[string]string, len(users))}
	for _, u := range users {
		o.panel[u["username"]] = u["role"]
	}
	reader := s.authRoles
	if reader == nil {
		reader = fallback
	}
	if reader != nil {
		o.withAuth = true
		o.auth, err = reader(ctx)
		if err != nil {
			return err
		}
	}
	before := o.Count()
	edit(o)
	if before > 0 && o.Count() == 0 {
		return ErrLastOperator
	}
	return nil
}

type operatorLockEntry struct {
	gate chan struct{}
	refs int
}

var operatorLocks = struct {
	sync.Mutex
	entries map[string]*operatorLockEntry
}{entries: map[string]*operatorLockEntry{}}

type operatorLockKey struct{}

type operatorHeld struct {
	key    string
	active atomic.Bool
}

// LockOperatorChanges serializes role changes across this process and other
// processes using the same panel database. The returned context allows nested
// calls from the same operation, such as a restore hook, to reuse the lock.
func (s *Store) LockOperatorChanges(ctx context.Context) (context.Context, func(), error) {
	key := s.operatorLockID
	if s.dialect == "postgres" {
		key = "postgres:" + s.operatorDSN
	}
	if key == "" {
		key = fmt.Sprintf("store:%p", s)
	}
	for _, held := range heldOperatorLocks(ctx) {
		if held.key == key && held.active.Load() {
			return ctx, func() {}, nil
		}
	}

	operatorLocks.Lock()
	entry := operatorLocks.entries[key]
	if entry == nil {
		entry = &operatorLockEntry{gate: make(chan struct{}, 1)}
		operatorLocks.entries[key] = entry
	}
	entry.refs++
	operatorLocks.Unlock()

	drop := func() {
		operatorLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(operatorLocks.entries, key)
		}
		operatorLocks.Unlock()
	}
	select {
	case entry.gate <- struct{}{}:
	case <-ctx.Done():
		drop()
		return ctx, nil, ctx.Err()
	}
	unlockLocal := func() {
		<-entry.gate
		drop()
	}
	var unlockExternal func()
	switch {
	case s.dialect == "postgres":
		release, err := s.lockPostgresOperators(ctx)
		if err != nil {
			unlockLocal()
			return ctx, nil, err
		}
		unlockExternal = release
	case s.operatorLockID != "":
		release, err := lockFileOperators(ctx, s.operatorLockID+".roles.lock")
		if err != nil {
			unlockLocal()
			return ctx, nil, err
		}
		unlockExternal = release
	}
	held := &operatorHeld{key: key}
	held.active.Store(true)
	next := append(slices.Clone(heldOperatorLocks(ctx)), held)
	var once sync.Once
	release := func() {
		once.Do(func() {
			held.active.Store(false)
			if unlockExternal != nil {
				unlockExternal()
			}
			unlockLocal()
		})
	}
	return context.WithValue(ctx, operatorLockKey{}, next), release, nil
}

func heldOperatorLocks(ctx context.Context) []*operatorHeld {
	held, _ := ctx.Value(operatorLockKey{}).([]*operatorHeld)
	return held
}

func sqliteOperatorLockID(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var main string
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			main = file
		}
	}
	return main, rows.Err()
}

func waitOperatorLock(ctx context.Context) error {
	timer := time.NewTimer(20 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Store) lockPostgresOperators(ctx context.Context) (func(), error) {
	db, err := sql.Open("pgx", s.operatorDSN)
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	closeAll := func() {
		_ = conn.Close()
		_ = db.Close()
	}
	var key int64
	if err := conn.QueryRowContext(ctx, "SELECT hashtext('fastygo/core/operator-roles/' || current_database() || '/' || COALESCE(current_schema(), ''))").Scan(&key); err != nil {
		closeAll()
		return nil, err
	}
	for {
		var ok bool
		if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&ok); err != nil {
			closeAll()
			return nil, err
		}
		if ok {
			break
		}
		if err := waitOperatorLock(ctx); err != nil {
			closeAll()
			return nil, err
		}
	}
	return func() {
		var unlocked bool
		_ = conn.QueryRowContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key).Scan(&unlocked)
		closeAll()
	}, nil
}
