package panel

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestConcurrentSessionDeletionOfParentIsFinal(t *testing.T) {
	f := newConcurrentSessionFixture(t, map[string]any{
		"panel.last_seen":            int64(100),
		"auth.password_confirmed_at": "confirmed",
		"auth.two_factor_setup":      "setup",
	})
	late := f.begin()
	remove := f.begin()
	remove.s.Forget("auth")
	remove.s.Forget("panel")
	f.save(remove)

	late.s.Put("auth.two_factor_setup", "changed setup")
	late.s.Put("panel.last_seen", int64(200))
	f.save(late)

	got := f.current()
	if got.Exists("auth") || got.Exists("panel") {
		t.Fatalf("late write restored a deleted parent: %v", got.All())
	}
}

func TestConcurrentSessionSecurityFieldsUseLastExplicitChange(t *testing.T) {
	decode := func(s string) map[string]any {
		var v map[string]any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v["data"].(map[string]any)
	}
	for _, key := range []string{"password_confirmed_at", "two_factor_setup", "two_factor_challenge"} {
		empty := []byte("{\"data\":{\"auth\":{}}}")
		present := []byte("{\"data\":{\"auth\":{\"" + key + "\":\"value\"}}}")
		changed := []byte("{\"data\":{\"auth\":{\"" + key + "\":\"new\"}}}")
		for _, tc := range []struct {
			name                      string
			original, current, stored []byte
			want                      []byte
		}{
			{"add while background runs", empty, empty, present, present},
			{"remove while background runs", present, present, empty, empty},
			{"explicit change", present, changed, present, changed},
			{"explicit delete", present, empty, changed, empty},
			{"late explicit change", present, changed, changed, changed},
		} {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				merged, ok := mergeSessionPayloads(tc.original, tc.current, tc.stored)
				if !ok {
					t.Fatal("merge failed")
				}
				if got, want := decode(string(merged)), decode(string(tc.want)); !reflect.DeepEqual(got, want) {
					t.Fatalf("merged = %v, want %v", got, want)
				}
			})
		}
	}
}
