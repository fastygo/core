//go:build linux

package appkit

import (
	"bufio"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
)

// memoryLimitPercent is the share of the cgroup memory limit used as the Go
// soft memory limit.
const memoryLimitPercent = 90

const cgroupRoot = "/sys/fs/cgroup"

// applyMemoryLimit sets a Go soft memory limit of about 90% of the cgroup v2
// memory limit when GOMEMLIMIT is not set. With one process per installation,
// this lets the garbage collector work harder before the container runs out of
// memory and the kernel kills the only process. It does nothing when
// GOMEMLIMIT is set, when the cgroup has no limit, or when the limit cannot be read.
func applyMemoryLimit() {
	if v, ok := os.LookupEnv("GOMEMLIMIT"); ok && strings.TrimSpace(v) != "" {
		return
	}
	limit, source, ok := cgroupMemoryLimit(cgroupRoot, "/proc/self/cgroup")
	if !ok {
		return
	}
	soft := limit / 100 * memoryLimitPercent
	debug.SetMemoryLimit(soft)
	slog.Info("Go memory limit set from the cgroup memory limit", "cgroup_limit_bytes", limit, "memory_limit_bytes", soft, "source", source)
}

// cgroupMemoryLimit returns the cgroup v2 memory limit of this process.
// It reads the process cgroup from procPath and uses the lowest memory.max
// from that cgroup up to the root, because a parent cgroup can be stricter.
func cgroupMemoryLimit(root, procPath string) (int64, string, bool) {
	rel := ""
	if f, err := os.Open(procPath); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if path, ok := strings.CutPrefix(sc.Text(), "0::"); ok {
				rel = strings.TrimPrefix(strings.TrimSpace(path), "/")
			}
		}
		_ = f.Close()
	}
	dir := filepath.Join(root, rel)
	var best int64
	source := ""
	for {
		if v, ok := readMemoryMax(filepath.Join(dir, "memory.max")); ok && (best == 0 || v < best) {
			best, source = v, filepath.Join(dir, "memory.max")
		}
		if dir == root || !strings.HasPrefix(dir, root) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return best, source, best > 0
}

func readMemoryMax(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	s := strings.TrimSpace(string(b))
	if s == "max" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}
