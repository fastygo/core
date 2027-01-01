package panel

import (
	"context"
	"testing"
	"time"

	"go.laravel.com/session"
)

type concurrentSessionFixture struct {
	t     *testing.T
	base  *session.MemoryStore
	store *mergingSessionStore
	id    string
}

type concurrentSessionRequest struct {
	ctx context.Context
	s   *session.Session
}

func newConcurrentSessionFixture(t *testing.T, initial map[string]any) *concurrentSessionFixture {
	t.Helper()
	base := session.NewMemoryStore(time.Hour)
	id := session.NewID()
	s := session.New(id, nil)
	for k, v := range initial {
		s.Put(k, v)
	}
	if err := base.Write(context.Background(), id, s.Encode(), session.Write{}); err != nil {
		t.Fatal(err)
	}
	return &concurrentSessionFixture{t: t, base: base, store: &mergingSessionStore{Store: base}, id: id}
}

func (f *concurrentSessionFixture) begin() concurrentSessionRequest {
	f.t.Helper()
	ctx := context.WithValue(context.Background(), sessionSnapshotKey{}, &sessionSnapshot{})
	b, err := f.store.Read(ctx, f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	return concurrentSessionRequest{ctx: ctx, s: session.New(f.id, b)}
}

func (f *concurrentSessionFixture) save(r concurrentSessionRequest) {
	f.t.Helper()
	if err := f.store.Write(r.ctx, f.id, r.s.Encode(), session.Write{Existing: true}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *concurrentSessionFixture) current() *session.Session {
	f.t.Helper()
	b, err := f.base.Read(context.Background(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	if b == nil {
		return nil
	}
	return session.New(f.id, b)
}

func TestConcurrentSessionWritesPreservePasswordConfirmation(t *testing.T) {
	f := newConcurrentSessionFixture(t, map[string]any{"panel.last_seen": int64(100), "panel.tenant": "acme"})
	background := f.begin()
	confirmation := f.begin()

	confirmedAt := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	confirmation.s.Put("auth.password_confirmed_at", confirmedAt)
	confirmation.s.Put("panel.last_seen", int64(300))
	f.save(confirmation)

	background.s.Put("panel.last_seen", int64(200))
	background.s.Put("panel.name", "Admin")
	f.save(background)

	got := f.current()
	if at, ok := got.Value[time.Time]("auth.password_confirmed_at"); !ok || !at.Equal(confirmedAt) {
		t.Fatalf("password confirmation was lost: %v, %v", at, ok)
	}
	if v, _ := got.Value[int64]("panel.last_seen"); v != 300 {
		t.Fatalf("last seen = %d, want 300", v)
	}
	if v, _ := got.Value[string]("panel.name"); v != "Admin" {
		t.Fatalf("name = %q, want Admin", v)
	}

	// Clearing a confirmation must also survive a stale concurrent write.
	stale := f.begin()
	clear := f.begin()
	clear.s.Forget("auth.password_confirmed_at")
	clear.s.Put("panel.tenant", "globex")
	f.save(clear)
	stale.s.Put("panel.last_seen", int64(400))
	f.save(stale)
	got = f.current()
	if got.Exists("auth.password_confirmed_at") {
		t.Fatal("stale request restored a cleared password confirmation")
	}
	if v, _ := got.Value[string]("panel.tenant"); v != "globex" {
		t.Fatalf("tenant = %q, want globex", v)
	}
}

func TestConcurrentSessionWritesDoNotRestoreDestroyedSession(t *testing.T) {
	f := newConcurrentSessionFixture(t, map[string]any{"panel.tenant": "acme"})
	stale := f.begin()
	if err := f.store.Destroy(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.save(stale)
	if f.current() != nil {
		t.Fatal("stale request restored a destroyed session")
	}
}

func TestConcurrentImpersonationClearsPasswordConfirmation(t *testing.T) {
	f := newConcurrentSessionFixture(t, nil)
	confirmation := f.begin()
	impersonation := f.begin()
	impersonation.s.Put("panel.impersonator", "admin")
	impersonation.s.Put("panel.impersonate_user", "editor")
	impersonation.s.Put("panel.impersonate_role", "editor")
	f.save(impersonation)

	confirmation.s.Put("auth.password_confirmed_at", time.Now().UTC())
	f.save(confirmation)
	got := f.current()
	if got.Exists("auth.password_confirmed_at") {
		t.Fatal("confirmation survived a concurrent impersonation change")
	}
	if v, _ := got.Value[string]("panel.impersonate_user"); v != "editor" {
		t.Fatalf("impersonated user = %q, want editor", v)
	}
}
