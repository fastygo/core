package storage_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/fastygo/core/storage"
)

func TestBlobStores(t *testing.T) {
	for name, s := range map[string]storage.Blobs{"dir": storage.Dir{Root: t.TempDir()}, "memory": storage.NewMemory()} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if err := s.Put(ctx, "uploads/abc", []byte("data")); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "uploads/abc")
			if err != nil || string(got) != "data" {
				t.Fatalf("get: %q %v", got, err)
			}
			if l, ok := s.(storage.Lister); !ok {
				t.Fatal("expected Lister")
			} else if keys, err := l.List(ctx, "uploads"); err != nil || len(keys) != 1 || keys[0] != "uploads/abc" {
				t.Fatalf("list: %v %v", keys, err)
			}
			if err := s.Delete(ctx, "uploads/abc"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "uploads/abc"); !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, osErr()) {
				t.Fatalf("missing: %v", err)
			}
			if err := s.Delete(ctx, "uploads/abc"); err != nil {
				t.Fatalf("delete missing: %v", err)
			}
			for _, bad := range []string{"", "../x", "uploads/../../x", "/abs", "a//b"} {
				if err := s.Put(ctx, bad, []byte("x")); err == nil {
					t.Errorf("key %q should be rejected", bad)
				}
			}
		})
	}
}

func osErr() error { return filepath.ErrBadPattern }
