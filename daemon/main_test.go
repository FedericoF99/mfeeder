package main

import (
	"log"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupLoggerOnFirstRun(t *testing.T) {
	d := t.TempDir()
	t.Setenv("MFEEDER_DATA_DIR", d)
	defer log.SetOutput(log.Writer())
	defer log.SetFlags(log.Flags())
	f, err := setupLogger()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := os.Stat(filepath.Join(d, "logs", filepath.Base(f.Name()))); err != nil {
		t.Fatal(err)
	}
}
