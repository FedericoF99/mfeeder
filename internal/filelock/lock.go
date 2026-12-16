package filelock

import (
	"fmt"
	"os"
)

// Lock waits for an exclusive lock on path. Close the returned file to release
// the lock. Keep the file on disk so waiting callers use the same file.
func Lock(path string) (*os.File, error) {
	return openLocked(path, true)
}

// TryLock acquires an exclusive lock on path or returns immediately with an error.
func TryLock(path string) (*os.File, error) {
	return openLocked(path, false)
}

func openLocked(path string, wait bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f, wait); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return f, nil
}
