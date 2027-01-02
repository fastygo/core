//go:build !unix && !windows

package appkit

import "fmt"

// acquireFileLock is not implemented on this platform.
func acquireFileLock(path string) (*InstanceLock, error) {
	return nil, fmt.Errorf("single-instance lock file %s: unsupported platform", path)
}
