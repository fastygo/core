package panel

import (
	"bytes"
	"encoding/json"
	"time"

	"go.laravel.com/session"
)

// fieldClockKey lives inside the session data. Laravel Go decodes only the
// known top-level payload fields, so a clock stored next to "data" would be
// dropped the next time the session is loaded and saved.
const fieldClockKey = "_panel_field_clock"

var trackedSessionFields = []string{
	"auth.password_confirmed_at",
	"auth.two_factor_setup",
	"auth.two_factor_challenge",
}

func (snap *sessionSnapshot) startWatcher(sess *session.Session) {
	if snap.stopWatch != nil {
		return
	}
	snap.stopWatch = make(chan struct{})
	snap.watchDone = make(chan struct{})
	initial := map[string][]byte{}
	for _, key := range trackedSessionFields {
		initial[key] = encodeSessionValue(sess, key)
	}
	go func() {
		defer close(snap.watchDone)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-snap.stopWatch:
				snap.observe(sess, initial)
				return
			case <-ticker.C:
				snap.observe(sess, initial)
			}
		}
	}()
}

func (snap *sessionSnapshot) stopWatcher() {
	if snap.stopWatch == nil {
		return
	}
	close(snap.stopWatch)
	<-snap.watchDone
	snap.stopWatch = nil
}

func encodeSessionValue(sess *session.Session, key string) []byte {
	b, err := json.Marshal(sess.Get(key))
	if err != nil {
		return nil
	}
	if !sess.Exists(key) {
		return nil
	}
	return b
}

func (snap *sessionSnapshot) observe(sess *session.Session, initial map[string][]byte) {
	now := time.Now().UnixNano()
	snap.changedMu.Lock()
	defer snap.changedMu.Unlock()
	if snap.changed == nil {
		snap.changed = map[string]int64{}
	}
	for _, key := range trackedSessionFields {
		cur := encodeSessionValue(sess, key)
		if !bytes.Equal(cur, initial[key]) {
			snap.changed[key] = now
			initial[key] = append([]byte(nil), cur...)
		}
	}
}

func (snap *sessionSnapshot) changeTime(key string) int64 {
	snap.changedMu.Lock()
	defer snap.changedMu.Unlock()
	return snap.changed[key]
}

func clockOf(clocks map[string]json.RawMessage, key string) int64 {
	var n int64
	_ = json.Unmarshal(clocks[key], &n)
	return n
}

func setClock(clocks map[string]json.RawMessage, key string, n int64) {
	b, _ := json.Marshal(n)
	clocks[key] = b
}

func mergeSessionPayloadsTracked(snap *sessionSnapshot, original, current, stored []byte) ([]byte, bool) {
	merged, ok := mergeSessionPayloads(original, current, stored)
	if !ok || snap == nil {
		return merged, ok
	}
	var o, c, s, m map[string]json.RawMessage
	if json.Unmarshal(original, &o) != nil || json.Unmarshal(current, &c) != nil || json.Unmarshal(stored, &s) != nil || json.Unmarshal(merged, &m) != nil {
		return merged, ok
	}
	od, _ := objectJSON(o["data"])
	cd, _ := objectJSON(c["data"])
	sd, _ := objectJSON(s["data"])
	md, _ := objectJSON(m["data"])
	clocks := map[string]json.RawMessage{}
	if obj, ok := objectJSON(sd[fieldClockKey]); ok {
		clocks = obj
	}
	if od == nil {
		od = map[string]json.RawMessage{}
	}
	if cd == nil {
		cd = map[string]json.RawMessage{}
	}
	if sd == nil {
		sd = map[string]json.RawMessage{}
	}
	if md == nil {
		md = map[string]json.RawMessage{}
	}
	changed := false
	for _, key := range trackedSessionFields {
		if sameJSON(sessionValue(od, key), sessionValue(cd, key)) {
			continue
		}
		if sessionValue(md, key) == nil && sessionValue(cd, key) != nil && sessionValue(sd, key) == nil {
			// A concurrent deletion removed this key or its parent.
			continue
		}
		currentAt := snap.changeTime(key)
		if currentAt == 0 {
			currentAt = time.Now().UnixNano()
		}
		storedAt := clockOf(clocks, key)
		storedChanged := !sameJSON(sessionValue(od, key), sessionValue(sd, key))
		if storedChanged && storedAt > currentAt {
			setSessionValue(md, key, sessionValue(sd, key))
			changed = true
			continue
		}
		setSessionValue(md, key, sessionValue(cd, key))
		setClock(clocks, key, currentAt)
		changed = true
	}
	// Carry the stored clocks forward even when this request changed none of
	// the tracked fields.
	if len(clocks) > 0 {
		if encoded, err := json.Marshal(clocks); err == nil && !sameJSON(md[fieldClockKey], encoded) {
			md[fieldClockKey] = encoded
			changed = true
		}
	}
	identityChanged := false
	for _, k := range []string{"panel.impersonator", "panel.impersonate_user", "panel.impersonate_role"} {
		if !sameJSON(sessionValue(od, k), sessionValue(cd, k)) || !sameJSON(sessionValue(od, k), sessionValue(sd, k)) {
			identityChanged = true
		}
	}
	if identityChanged && sessionValue(md, "auth.password_confirmed_at") != nil {
		setSessionValue(md, "auth.password_confirmed_at", nil)
		changed = true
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
