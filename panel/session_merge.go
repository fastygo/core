package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/fnv"
	"strings"
	"sync"

	"go.laravel.com/crypt"
	"go.laravel.com/middleware"
	"go.laravel.com/session"
	"go.laravel.com/web"
)

type sessionSnapshotKey struct{}

type sessionSnapshot struct {
	id       string
	original []byte
}

// WithConcurrentSessions preserves changes made by overlapping requests that
// share a session. Laravel Go loads a separate snapshot for every request and
// saves the whole snapshot at the end, so a slow background request could
// otherwise erase a password confirmation, tenant switch, or impersonation
// change made while it was running.
func WithConcurrentSessions(stack web.Stack, encrypted bool) web.Stack {
	out := make(web.Stack, 0, len(stack)+1)
	for _, mw := range stack {
		var start middleware.StartSession
		switch v := mw.(type) {
		case middleware.StartSession:
			start = v
		case *middleware.StartSession:
			if v != nil {
				start = *v
			}
		}
		if start.Store == nil {
			out = append(out, mw)
			continue
		}
		store := &mergingSessionStore{Store: start.Store, encrypted: encrypted}
		start.Store = wrapSessionStore(store)
		out = append(out, sessionSnapshotMiddleware{}, start)
	}
	return out
}

type sessionSnapshotMiddleware struct{}

func (sessionSnapshotMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	ctx := context.WithValue(r.Context(), sessionSnapshotKey{}, &sessionSnapshot{})
	return next(r.WithContext(ctx))
}

type mergingSessionStore struct {
	session.Store
	encrypted bool
	locks     [64]sync.Mutex
}

func (s *mergingSessionStore) lock(id string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	m := &s.locks[h.Sum32()%uint32(len(s.locks))]
	m.Lock()
	return m.Unlock
}

func (s *mergingSessionStore) decode(ctx context.Context, b []byte) ([]byte, error) {
	if !s.encrypted {
		return b, nil
	}
	e, err := crypt.From(ctx)
	if err != nil {
		return nil, err
	}
	v, err := e.DecryptString(string(b))
	return []byte(v), err
}

func (s *mergingSessionStore) encode(ctx context.Context, b []byte) ([]byte, error) {
	if !s.encrypted {
		return b, nil
	}
	e, err := crypt.From(ctx)
	if err != nil {
		return nil, err
	}
	return []byte(e.EncryptString(string(b))), nil
}

func (s *mergingSessionStore) Read(ctx context.Context, id string) ([]byte, error) {
	b, err := s.Store.Read(ctx, id)
	if err != nil {
		return nil, err
	}
	if snap, ok := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot); ok && b != nil {
		if plain, err := s.decode(ctx, b); err == nil {
			snap.id = id
			snap.original = bytes.Clone(plain)
		}
	}
	return b, nil
}

func (s *mergingSessionStore) Write(ctx context.Context, id string, payload []byte, write session.Write) error {
	defer s.lock(id)()
	snap, ok := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot)
	if !ok || !write.Existing || snap.id != id || snap.original == nil {
		return s.Store.Write(ctx, id, payload, write)
	}
	latest, err := s.Store.Read(ctx, id)
	if err != nil {
		return err
	}
	if latest == nil {
		// Preserve the underlying store's behavior for destroyed or expired sessions.
		return s.Store.Write(ctx, id, payload, write)
	}
	current, err := s.decode(ctx, payload)
	if err != nil {
		return err
	}
	stored, err := s.decode(ctx, latest)
	if err != nil {
		// Let the original value replace an unreadable stored session.
		return s.Store.Write(ctx, id, payload, write)
	}
	merged, ok := mergeSessionPayloads(snap.original, current, stored)
	if !ok {
		return s.Store.Write(ctx, id, payload, write)
	}
	if !bytes.Equal(merged, current) {
		payload, err = s.encode(ctx, merged)
		if err != nil {
			return err
		}
	}
	return s.Store.Write(ctx, id, payload, write)
}

func (s *mergingSessionStore) Destroy(ctx context.Context, id string) error {
	defer s.lock(id)()
	return s.Store.Destroy(ctx, id)
}

func sameJSON(a, b json.RawMessage) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	da := json.NewDecoder(bytes.NewReader(a))
	db := json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	ax, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return bytes.Equal(ax, by)
}

// mergeSessionMap keeps the stored value of every key the current request did
// not change, and applies every key the current request added, changed, or removed.
func objectJSON(v json.RawMessage) (map[string]json.RawMessage, bool) {
	if len(v) == 0 {
		return nil, false
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(v, &o) != nil || o == nil {
		return nil, false
	}
	return o, true
}

// mergeSessionMap keeps the stored value of every key the current request did
// not change, and applies every key the current request added, changed, or removed.
func mergeSessionMap(original, current, stored map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(stored))
	for k, v := range stored {
		out[k] = v
	}
	keys := make(map[string]bool)
	for k := range original {
		keys[k] = true
	}
	for k := range current {
		keys[k] = true
	}
	for k := range keys {
		if sameJSON(original[k], current[k]) {
			continue
		}
		// Laravel Go stores dotted session keys as nested objects.
		o, okO := objectJSON(original[k])
		c, okC := objectJSON(current[k])
		st, okS := objectJSON(stored[k])
		if okC && okS && (okO || original[k] == nil) && !sameJSON(original[k], stored[k]) {
			if o == nil {
				o = map[string]json.RawMessage{}
			}
			if merged, err := json.Marshal(mergeSessionMap(o, c, st)); err == nil {
				out[k] = merged
				continue
			}
		}
		if v, ok := current[k]; ok {
			out[k] = v
		} else {
			delete(out, k)
		}
	}
	return out
}

func sessionValue(data map[string]json.RawMessage, key string) json.RawMessage {
	parts := strings.Split(key, ".")
	cur := data
	for i, p := range parts {
		v := cur[p]
		if i == len(parts)-1 {
			return v
		}
		next, ok := objectJSON(v)
		if !ok {
			return nil
		}
		cur = next
	}
	return nil
}

func setSessionValue(data map[string]json.RawMessage, key string, value json.RawMessage) {
	parts := strings.Split(key, ".")
	setNestedSessionValue(data, parts, value)
}

func setNestedSessionValue(data map[string]json.RawMessage, parts []string, value json.RawMessage) {
	if len(parts) == 1 {
		if value == nil {
			delete(data, parts[0])
		} else {
			data[parts[0]] = value
		}
		return
	}
	next, ok := objectJSON(data[parts[0]])
	if !ok {
		if value == nil {
			return
		}
		next = map[string]json.RawMessage{}
	}
	setNestedSessionValue(next, parts[1:], value)
	if b, err := json.Marshal(next); err == nil {
		data[parts[0]] = b
	}
}

func mergeSessionPayloads(original, current, stored []byte) ([]byte, bool) {
	var o, c, s map[string]json.RawMessage
	if json.Unmarshal(original, &o) != nil || json.Unmarshal(current, &c) != nil || json.Unmarshal(stored, &s) != nil {
		return nil, false
	}
	if o == nil || c == nil || s == nil {
		return nil, false
	}
	parseData := func(p map[string]json.RawMessage) (map[string]json.RawMessage, bool) {
		d := map[string]json.RawMessage{}
		if raw, ok := p["data"]; ok && string(raw) != "null" {
			if json.Unmarshal(raw, &d) != nil {
				return nil, false
			}
		}
		return d, true
	}
	od, ok1 := parseData(o)
	cd, ok2 := parseData(c)
	sd, ok3 := parseData(s)
	if !ok1 || !ok2 || !ok3 {
		return nil, false
	}
	data := mergeSessionMap(od, cd, sd)

	// Idle activity must not move backwards when an older request finishes last.
	const seen = "panel.last_seen"
	cv, sv := sessionValue(cd, seen), sessionValue(sd, seen)
	var a, b float64
	if cv != nil && sv != nil && json.Unmarshal(cv, &a) == nil && json.Unmarshal(sv, &b) == nil {
		if b > a {
			setSessionValue(data, seen, sv)
		} else {
			setSessionValue(data, seen, cv)
		}
	}

	// A password confirmation made under one identity must not survive a
	// concurrent change of the impersonated identity.
	identityChanged := func(from, to map[string]json.RawMessage) bool {
		for _, k := range []string{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role"} {
			if !sameJSON(sessionValue(from, k), sessionValue(to, k)) {
				return true
			}
		}
		return false
	}
	if identityChanged(od, cd) || identityChanged(od, sd) {
		setSessionValue(data, "auth.password_confirmed_at", nil)
	}

	out := mergeSessionMap(o, c, s)
	encodedData, err := json.Marshal(data)
	if err != nil {
		return nil, false
	}
	out["data"] = encodedData
	encoded, err := json.Marshal(out)
	return encoded, err == nil
}

type mergingUsers struct {
	*mergingSessionStore
	users session.UserSessions
}

func (s mergingUsers) DestroyOthers(ctx context.Context, userID, except string) error {
	return s.users.DestroyOthers(ctx, userID, except)
}

type mergingGC struct {
	*mergingSessionStore
	gc session.GarbageCollector
}

func (s mergingGC) CollectGarbage(ctx context.Context) error { return s.gc.CollectGarbage(ctx) }

type mergingUsersGC struct {
	mergingUsers
	gc session.GarbageCollector
}

func (s mergingUsersGC) CollectGarbage(ctx context.Context) error { return s.gc.CollectGarbage(ctx) }

func wrapSessionStore(s *mergingSessionStore) session.Store {
	u, hasUsers := s.Store.(session.UserSessions)
	g, hasGC := s.Store.(session.GarbageCollector)
	switch {
	case hasUsers && hasGC:
		return mergingUsersGC{mergingUsers: mergingUsers{mergingSessionStore: s, users: u}, gc: g}
	case hasUsers:
		return mergingUsers{mergingSessionStore: s, users: u}
	case hasGC:
		return mergingGC{mergingSessionStore: s, gc: g}
	default:
		return s
	}
}
