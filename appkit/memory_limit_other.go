//go:build !linux

package appkit

// applyMemoryLimit does nothing outside Linux, where there is no cgroup v2.
func applyMemoryLimit() {}
