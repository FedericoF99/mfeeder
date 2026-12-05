//go:build windows

package main

import (
	"path/filepath"
	"testing"
)

func TestRecorderLockProtectsStartupRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mfeeder.db")
	first, err := lockRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if second, err := lockRecorder(path); err == nil {
		second.Close()
		t.Fatal("second recorder acquired the same database")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := lockRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
}
