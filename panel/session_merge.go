package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"strings"
	"sync"
	"sync/atomic"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/middleware"
	"go.laravel.com/session"
	"go.laravel.com/web"
)

type sessionSnapshotKey struct{}

// sessionWatcherOff disables the per-request session watcher. Only test
// binaries set it, through SetSessionWatcherDisabled, to benchmark its cost.
var sessionWatcherOff atomic.Bool

type sessionSnapshot struct {
	id       string
	original []byte
	// ended means another request destroyed or regenerated the session first.
	ended atomic.Bool
	// cookieID is the session ID carried by the request cookie.
	cookieID string
	// deferred means this request's Destroy of its own session was postponed
	// until the replacement session is written.
	deferred bool
	// invalidated means this request destroyed a session ID.
	invalidated bool
	changedMu   sync.Mutex
	changed     map[string]int64
	stopWatch   chan struct{}
	watchDone   chan struct{}
	// beforeEnd is the latest stored state just before this request ended the original session.
	beforeEnd    []byte
	pendingStore *mergingSessionStore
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
		store := &mergingSessionStore{Store: start.Store, encrypted: encrypted, sql: sqlSessionsOf(start.Store)}
		start.Store = wrapSessionStore(store)
		out = append(out, sessionSnapshotMiddleware{cookie: ""}, staleGuestCookieMiddleware{}, start, sessionWatchMiddleware{})
	}
	return out
}

type sessionSnapshotMiddleware struct{ cookie string }

func (sessionSnapshotMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	snap := &sessionSnapshot{}
	if c, err := r.Cookie(config.From(r).Session.Cookie); err == nil {
		snap.cookieID = c.Value
	}
	ctx := context.WithValue(r.Context(), sessionSnapshotKey{}, snap)
	defer snap.clearPending()
	defer snap.stopWatcher()
	return next(r.WithContext(ctx))
}

type sessionWatchMiddleware struct{}

func (sessionWatchMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	if snap, ok := r.Context().Value(sessionSnapshotKey{}).(*sessionSnapshot); ok && r.HasSession() && !sessionWatcherOff.Load() {
		snap.startWatcher(r.Session())
	}
	return next(r)
}

// clearPending is called outside the store locks when a request finishes.
func (snap *sessionSnapshot) clearPending() {
	if snap.pendingStore == nil {
		return
	}
	s := snap.pendingStore
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	delete(s.pending, snap)
}

type mergingSessionStore struct {
	session.Store
	encrypted bool
	locks     [64]sync.Mutex
	// revocation serializes user-wide revocation with session writes and
	// tracks sessions between deleting their old ID and saving the new one.
	revocation sync.RWMutex
	pending    map[*sessionSnapshot]string
	pendingMu  sync.Mutex
	sql        *sqlSessions
	memory     *memoryLineage
	memoryOnce sync.Once
}

func (s *mergingSessionStore) lock(id string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	m := &s.locks[h.Sum32()%uint32(len(s.locks))]
	s.revocation.RLock()
	m.Lock()
	return func() {
		m.Unlock()
		s.revocation.RUnlock()
	}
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
	if snap, ok := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot); ok {
		if snap.cookieID == "" {
			snap.cookieID = id
		}
		if b != nil {
			if plain, err := s.decode(ctx, b); err == nil {
				snap.id = id
				snap.original = bytes.Clone(plain)
			}
		}
	}
	return b, nil
}

var errUnmergeableSession = errors.New("cannot merge session changes")

func (s *mergingSessionStore) Write(ctx context.Context, id string, payload []byte, write session.Write) error {
	defer s.lock(id)()
	if snap, ok := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot); ok && snap.pendingStore != nil {
		defer snap.clearPending()
	}
	snap, ok := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot)
	if !ok {
		return s.Store.Write(ctx, id, payload, write)
	}
	if snap.ended.Load() {
		return nil
	}
	if snap.deferred && !write.Existing && id != snap.id {
		return s.finishRotate(ctx, snap, id, payload, write)
	}
	if snap.original == nil {
		if snap.invalidated && decodedUser(s, ctx, payload) == "" && snap.cookieID != "" {
			if err := s.endLineage(ctx, snap.cookieID); err != nil {
				return err
			}
		}
		return s.Store.Write(ctx, id, payload, write)
	}
	if !write.Existing {
		return s.Store.Write(ctx, id, payload, write)
	}
	if snap.id != id {
		return nil
	}
	return s.writeExisting(ctx, snap, id, payload, write)
}

func decodedUser(s *mergingSessionStore, ctx context.Context, payload []byte) string {
	plain, err := s.decode(ctx, payload)
	if err != nil {
		return ""
	}
	return payloadUser(plain)
}

func (s *mergingSessionStore) finishRotate(ctx context.Context, snap *sessionSnapshot, id string, payload []byte, write session.Write) error {
	sessionRotateTestHook.call("before-write", snap.id, id)
	current, err := s.decode(ctx, payload)
	if err != nil {
		return err
	}
	logout := payloadUser(current) == ""
	if !logout && snap.beforeEnd != nil {
		originalUser, currentUser := payloadUser(snap.original), payloadUser(current)
		if originalUser != "" && originalUser == currentUser && payloadUser(snap.beforeEnd) == originalUser {
			merged, ok := mergeSessionPayloads(snap.original, current, snap.beforeEnd)
			if !ok {
				return errUnmergeableSession
			}
			merged, ok = restrictRegeneratedAuth(merged, current)
			if !ok {
				return errUnmergeableSession
			}
			current = merged
		}
	}
	storedPayload, err := s.encode(ctx, current)
	if err != nil {
		return err
	}
	ok, err := s.rotate(ctx, snap.id, id, storedPayload, write, logout)
	if err != nil {
		return err
	}
	if !ok {
		snap.ended.Store(true)
	}
	return nil
}

func (s *mergingSessionStore) writeExisting(ctx context.Context, snap *sessionSnapshot, id string, payload []byte, write session.Write) error {
	for attempt := 0; attempt < 8; attempt++ {
		var latest []byte
		var version int64
		if s.sql != nil {
			got, err := s.sql.readVersion(ctx, id)
			if err != nil {
				return err
			}
			if got.missing {
				return nil
			}
			latest = got.payload
			version = got.version
		} else {
			var err error
			latest, err = s.Store.Read(ctx, id)
			if err != nil {
				return err
			}
			if latest == nil {
				return nil
			}
		}
		current, err := s.decode(ctx, payload)
		if err != nil {
			return err
		}
		stored, err := s.decode(ctx, latest)
		if err != nil {
			return err
		}
		merged, ok := mergeSessionPayloadsTracked(snap, snap.original, current, stored)
		if !ok {
			return errUnmergeableSession
		}
		out := payload
		if !bytes.Equal(merged, current) {
			out, err = s.encode(ctx, merged)
			if err != nil {
				return err
			}
		}
		if s.sql == nil {
			return s.Store.Write(ctx, id, out, write)
		}
		swapped, err := s.sql.cas(ctx, id, version, out, write)
		if err != nil {
			return err
		}
		if swapped {
			return nil
		}
	}
	return errSessionConflict
}

func payloadUser(b []byte) string {
	var p struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &p) != nil {
		return ""
	}
	var user string
	_ = json.Unmarshal(sessionValue(p.Data, session.UserIDKey), &user)
	return user
}

func (s *mergingSessionStore) Destroy(ctx context.Context, id string) error {
	unlock := s.lock(id)
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	release := func() {
		if locked {
			locked = false
			unlock()
		}
	}
	snap, _ := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot)
	if snap != nil {
		snap.invalidated = true
	}
	if snap != nil && snap.id == id && snap.original != nil {
		latest, err := s.Store.Read(ctx, id)
		var plain []byte
		if err == nil && latest != nil {
			plain, err = s.decode(ctx, latest)
		}
		if err != nil || latest == nil {
			snap.ended.Store(true)
			if err := s.endLineage(ctx, id); err != nil {
				return err
			}
			release()
			sessionRotateTestHook.call("after-destroy", id, "")
			return nil
		}
		snap.beforeEnd = plain
		snap.deferred = true
		if user := payloadUser(plain); user != "" {
			s.pendingMu.Lock()
			if s.pending == nil {
				s.pending = make(map[*sessionSnapshot]string)
			}
			s.pending[snap] = user
			s.pendingMu.Unlock()
			snap.pendingStore = s
		}
		if err := s.deferDestroy(ctx, id, payloadUser(plain)); err != nil {
			return err
		}
		release()
		sessionRotateTestHook.call("after-destroy", id, "")
		return nil
	}
	return s.endLineage(ctx, id)
}

func restrictRegeneratedAuth(merged, current []byte) ([]byte, bool) {
	var m, c map[string]json.RawMessage
	if json.Unmarshal(merged, &m) != nil || json.Unmarshal(current, &c) != nil {
		return nil, false
	}
	md, _ := objectJSON(m["data"])
	cd, _ := objectJSON(c["data"])
	changed := false
	for _, k := range []string{"auth.password_confirmed_at", "auth.two_factor_setup", "auth.two_factor_challenge"} {
		if sessionValue(cd, k) == nil && sessionValue(md, k) != nil {
			setSessionValue(md, k, nil)
			changed = true
		}
	}
	if !changed {
		return merged, true
	}
	data, err := json.Marshal(md)
	if err != nil {
		return nil, false
	}
	m["data"] = data
	out, err := json.Marshal(m)
	return out, err == nil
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
// mergeSessionMaps merges nested session objects and reports false when they
// nest deeper than maxNestingDepth.
func mergeSessionMaps(original, current, stored map[string]json.RawMessage) (map[string]json.RawMessage, bool) {
	tooDeep := false
	out := mergeSessionMap(original, current, stored, 1, &tooDeep)
	return out, !tooDeep
}

func mergeSessionMap(original, current, stored map[string]json.RawMessage, depth int, tooDeep *bool) map[string]json.RawMessage {
	if depth > maxNestingDepth {
		*tooDeep = true
		return stored
	}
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
			// This request did not touch the key. Keep the stored value,
			// including its absence when another request deleted it.
			continue
		}
		// A concurrent deletion of a parent deletes everything below it.
		if v, ok := current[k]; ok {
			o, okO := objectJSON(original[k])
			c, okC := objectJSON(v)
			st, okS := objectJSON(stored[k])
			if okO && okC {
				if _, exists := stored[k]; !exists {
					continue
				}
				if !okS {
					// Another request replaced the whole object; keep that replacement.
					continue
				}
			}
			// Laravel Go stores dotted session keys as nested objects.
			if okC && okS && (okO || original[k] == nil) && !sameJSON(original[k], stored[k]) {
				if o == nil {
					o = map[string]json.RawMessage{}
				}
				if merged, err := json.Marshal(mergeSessionMap(o, c, st, depth+1, tooDeep)); err == nil {
					out[k] = merged
					continue
				}
			}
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
	data, ok := mergeSessionMaps(od, cd, sd)
	if !ok {
		return nil, false
	}

	// Identity fields describe one signed-in user or impersonation and must
	// come from a single version of the session.
	for _, group := range [][]string{
		{"_auth.web.id", "_auth.web.fingerprint"},
		{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role"},
	} {
		changed := false
		for _, k := range group {
			if !sameJSON(sessionValue(od, k), sessionValue(cd, k)) {
				changed = true
			}
		}
		source := sd
		if changed {
			source = cd
		}
		for _, k := range group {
			setSessionValue(data, k, sessionValue(source, k))
		}
	}

	// Idle activity must not move backwards when an older request finishes last.
	const seen = "panel.last_seen"
	cv, sv := sessionValue(cd, seen), sessionValue(sd, seen)
	var a, b float64
	// Update the timestamp only if the merged session still contains it.
	if sessionValue(data, seen) == nil {
		cv, sv = nil, nil
	}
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

	out, ok := mergeSessionMaps(o, c, s)
	if !ok {
		return nil, false
	}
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
	s.revocation.Lock()
	defer s.revocation.Unlock()
	current, _ := ctx.Value(sessionSnapshotKey{}).(*sessionSnapshot)
	s.pendingMu.Lock()
	for snap, user := range s.pending {
		// A regeneration has removed the old ID but has not saved the new one.
		// It must not escape this revocation by saving the replacement later.
		if user == userID && snap != current {
			snap.ended.Store(true)
		}
	}
	s.pendingMu.Unlock()
	keep := ""
	if current != nil && current.deferred {
		keep = current.id
	}
	if s.sql != nil {
		return s.sql.destroyOthers(ctx, userID, except, keep)
	}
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
