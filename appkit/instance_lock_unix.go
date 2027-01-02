//go:build unix

package appkit

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// acquireFileLock takes a non-blocking exclusive flock on path. The kernel
// releases the lock when the file descriptor is closed or the process exits.
func acquireFileLock(path string) (*InstanceLock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o640)
	if err != nil {
		return nil, fmt.Errorf("single-instance lock: %w", err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		holder := readLockHolder(path)
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, &lockHeldError{where: "file " + path, holder: holder}
		}
		return nil, fmt.Errorf("single-instance lock file %s: %w", path, err)
	}
	if err := writeLockHolder(f); err != nil {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		_ = f.Close()
		return nil, fmt.Errorf("single-instance lock file %s: %w", path, err)
	}
	return &InstanceLock{desc: "file " + path, release: func() error {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		return f.Close()
	}}, nil
}

func writeLockHolder(f *os.File) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.WriteAt([]byte("pid="+strconv.Itoa(os.Getpid())+"\n"), 0)
	return err
}

func readLockHolder(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	pid, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "pid=")
	if !ok || pid == "" {
		return ""
	}
	return "pid " + pid
}
