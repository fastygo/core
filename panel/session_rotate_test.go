package panel

import (
	"context"
	"testing"
	"time"

	"go.laravel.com/session"
)

func rotateSnapshot(id string, original []byte) (context.Context, *sessionSnapshot) {
	snap := &sessionSnapshot{id: id, original: original, cookieID: id}
	return context.WithValue(context.Background(), sessionSnapshotKey{}, snap), snap
}

func TestRotateWindowLogout(t *testing.T) {
	for _, loadedBefore := range []bool{true, false} {
		name := "logout loaded after destroy"
		if loadedBefore {
			name = "logout loaded before destroy"
		}
		t.Run(name, func(t *testing.T) {
			base := session.NewMemoryStore(time.Hour)
			store := &mergingSessionStore{Store: base, memory: newMemoryLineage()}
			id := session.NewID()
			payload := []byte(`{"token":"tok","data":{"_auth":{"web":{"id":"user-1"}},"auth":{"password_confirmed_at":"2027-01-01T00:00:00Z"}}}`)
			if err := base.Write(context.Background(), id, payload, session.Write{}); err != nil {
				t.Fatal(err)
			}

			logoutCtx, _ := rotateSnapshot(id, payload)
			if loadedBefore {
				if _, err := store.Read(logoutCtx, id); err != nil {
					t.Fatal(err)
				}
			}

			regenCtx, _ := rotateSnapshot(id, payload)
			if _, err := store.Read(regenCtx, id); err != nil {
				t.Fatal(err)
			}
			if err := store.Destroy(regenCtx, id); err != nil {
				t.Fatal(err)
			}

			if !loadedBefore {
				if _, err := store.Read(logoutCtx, id); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Destroy(logoutCtx, id); err != nil {
				t.Fatal(err)
			}
			logoutID := session.NewID()
			empty := []byte(`{"token":"guest","data":{}}`)
			if err := store.Write(logoutCtx, logoutID, empty, session.Write{}); err != nil {
				t.Fatal(err)
			}

			newID := session.NewID()
			if err := store.Write(regenCtx, newID, payload, session.Write{}); err != nil {
				t.Fatal(err)
			}
			got, err := base.Read(context.Background(), newID)
			if err != nil {
				t.Fatal(err)
			}
			if got != nil {
				t.Fatalf("late regeneration created a session after logout: %s", got)
			}
			if old, _ := base.Read(context.Background(), id); old != nil {
				t.Fatalf("old session survived logout: %s", old)
			}
		})
	}
}
