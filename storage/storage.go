// Package storage stores backup files behind one interface.
// The default backend is the local data directory; memory is used when no data directory is set.
package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// ErrNotFound is returned when a file does not exist.
var ErrNotFound = errors.New("storage: not found")

// Blobs stores opaque files by slash-separated key, for example "backups/<name>".
type Blobs interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Lister is optionally implemented by Blobs stores that can enumerate keys under a prefix.
type Lister interface {
	List(ctx context.Context, prefix string) ([]string, error)
}

func clean(key string) (string, error) {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") {
		return "", errors.New("storage: invalid key")
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("storage: invalid key")
		}
	}
	return key, nil
}

// Dir stores files under a root directory.
type Dir struct{ Root string }

func (d Dir) path(key string) (string, error) {
	k, err := clean(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(d.Root, filepath.FromSlash(k)), nil
}

func (d Dir) Put(_ context.Context, key string, data []byte) error {
	p, err := d.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o640)
}

func (d Dir) Get(_ context.Context, key string) ([]byte, error) {
	p, err := d.path(key)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

func (d Dir) Delete(_ context.Context, key string) error {
	p, err := d.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d Dir) List(_ context.Context, prefix string) ([]string, error) {
	k, err := clean(strings.TrimSuffix(prefix, "/"))
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(d.Root, filepath.FromSlash(k))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		out = append(out, k+"/"+e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// Memory stores files in process memory.
type Memory struct {
	mu sync.Mutex
	m  map[string][]byte
}

func NewMemory() *Memory { return &Memory{m: map[string][]byte{}} }

func (m *Memory) Put(_ context.Context, key string, data []byte) error {
	if _, err := clean(key); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[key] = append([]byte(nil), data...)
	return nil
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.m[key]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), b...), nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, key)
	return nil
}

func (m *Memory) List(_ context.Context, prefix string) ([]string, error) {
	k, err := clean(strings.TrimSuffix(prefix, "/"))
	if err != nil {
		return nil, err
	}
	want := k + "/"
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for key := range m.m {
		if strings.HasPrefix(key, want) && !strings.Contains(strings.TrimPrefix(key, want), "/") {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out, nil
}
