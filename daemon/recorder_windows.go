//go:build windows

package main

import (
	"fmt"
	"mfeeder/internal/filelock"
	"os"
)

// Startup recovery may only clear pending rows after the previous recorder
// has exited. Windows releases the file lock even on forced termination.
func lockRecorder(dbPath string) (*os.File, error) {
	f, err := filelock.TryLock(dbPath + ".lock")
	if err != nil {
		return nil, fmt.Errorf("cannot acquire recorder lock for %s: %w", dbPath, err)
	}
	return f, nil
}
