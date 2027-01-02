package panel

import (
	"testing"
	"time"
)

func TestExplicitFieldChangeUsesChangeTime(t *testing.T) {
	original := []byte(`{"data":{"auth":{"password_confirmed_at":"old"}}}`)
	earlier := []byte(`{"data":{"auth":{"password_confirmed_at":"earlier"}}}`)
	later := []byte(`{"data":{"_panel_field_clock":{"auth.password_confirmed_at":200},"auth":{"password_confirmed_at":"later"}}}`)
	snap := &sessionSnapshot{changed: map[string]int64{"auth.password_confirmed_at": 100}}
	merged, ok := mergeSessionPayloadsTracked(snap, original, earlier, later)
	if !ok {
		t.Fatal("merge failed")
	}
	if string(merged) == "" || !containsBytes(merged, []byte("later")) || containsBytes(merged, []byte("earlier")) {
		t.Fatalf("earlier explicit change overwrote later stored change: %s", merged)
	}

	// The reverse order: the current request changed the field later, so it wins
	// even though the stored change was written by another request.
	earlierStored := []byte(`{"data":{"_panel_field_clock":{"auth.password_confirmed_at":50},"auth":{"password_confirmed_at":"earlier"}}}`)
	snap = &sessionSnapshot{changed: map[string]int64{"auth.password_confirmed_at": 100}}
	merged, ok = mergeSessionPayloadsTracked(snap, original, []byte(`{"data":{"auth":{"password_confirmed_at":"later"}}}`), earlierStored)
	if !ok {
		t.Fatal("merge failed")
	}
	if !containsBytes(merged, []byte("later")) || containsBytes(merged, []byte("earlier")) {
		t.Fatalf("later explicit change lost to earlier stored change: %s", merged)
	}
	// The clock is kept inside the session data so loading and saving the
	// session through Laravel Go does not drop it.
	if !containsBytes(merged, []byte("_panel_field_clock")) {
		t.Fatalf("field clock missing: %s", merged)
	}
	_ = time.Now
}

func containsBytes(b, sub []byte) bool {
	return len(b) >= len(sub) && stringIndex(string(b), string(sub)) >= 0
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
