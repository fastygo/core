//go:build linux

package appkit

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
}

func TestCgroupMemoryLimit(t *testing.T) {
	cases := []struct {
		name   string
		proc   string
		files  map[string]string
		want   int64
		wantOK bool
	}{
		{"leaf limit", "0::/agent/workload\n", map[string]string{"agent/workload/memory.max": "536870912\n", "agent/memory.max": "max\n"}, 536870912, true},
		{"parent stricter", "0::/agent/workload\n", map[string]string{"agent/workload/memory.max": "1073741824\n", "agent/memory.max": "268435456\n"}, 268435456, true},
		{"unlimited", "0::/agent/workload\n", map[string]string{"agent/workload/memory.max": "max\n", "agent/memory.max": "max\n"}, 0, false},
		{"root process", "0::/\n", map[string]string{"memory.max": "104857600\n"}, 104857600, true},
		{"no cgroup v2 line", "1:memory:/x\n", map[string]string{"memory.max": "max\n"}, 0, false},
		{"garbage", "0::/a\n", map[string]string{"a/memory.max": "lots\n"}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			proc := filepath.Join(root, "proc-cgroup")
			writeFile(t, proc, c.proc)
			for p, content := range c.files {
				writeFile(t, filepath.Join(root, p), content)
			}
			got, _, ok := cgroupMemoryLimit(root, proc)
			if ok != c.wantOK || got != c.want {
				t.Fatalf("cgroupMemoryLimit = %d, %v; want %d, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}
