//go:build windows

package appkit

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// The lock covers one byte far past the holder record, so other processes can
// still read the record while the lock is held. Windows releases the lock when
// the handle is closed or the process exits.
const windowsLockOffset = 1 << 30

func acquireFileLock(path string) (*InstanceLock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o640)
	if err != nil {
		return nil, fmt.Errorf("single-instance lock: %w", err)
	}
	ol := &windows.Overlapped{Offset: windowsLockOffset}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err != nil {
		holder := readLockHolder(path)
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
			return nil, &lockHeldError{where: "file " + path, holder: holder}
		}
		return nil, fmt.Errorf("single-instance lock file %s: %w", path, err)
	}
	if err := writeLockHolder(f); err != nil {
		_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, ol)
		_ = f.Close()
		return nil, fmt.Errorf("single-instance lock file %s: %w", path, err)
	}
	return &InstanceLock{desc: "file " + path, release: func() error {
		_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{Offset: windowsLockOffset})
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
