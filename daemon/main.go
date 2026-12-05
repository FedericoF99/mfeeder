package main

import (
	"context"
	"fmt"
	"log"
	"mfeeder/internal/appdata"
	"mfeeder/internal/config"
	"mfeeder/internal/sqlite"
	"mfeeder/internal/watcher/factory"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	logFile, err := setupLogger()
	if err != nil {
		log.Fatal(err)
	}
	defer logFile.Close()

	err = run()
	if err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.LoadConfig(true)
	if err != nil {
		return err
	}

	path, err := appdata.DbFile()
	if err != nil {
		return err
	}

	lock, err := lockRecorder(path)
	if err != nil {
		return err
	}
	defer lock.Close()

	db, err := sqlite.Init()
	if err != nil {
		return err
	}
	defer db.Close()

	err = sqlite.StartupClean(context.Background(), db)
	if err != nil {
		return err
	}

	watcher := factory.NewWatcher(cfg)
	events, err := watcher.Watch()
	if err != nil {
		return err
	}
	defer watcher.Close()

	log.Println("Watcher started")

	for event := range events {
		// A final flush has its own deadline and completes before Windows is
		// told that the session can end.
		timeout := 15 * time.Second
		if event.Flushed != nil {
			timeout = 5 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err := sqlite.ApplyEvent(ctx, db, event)
		cancel()

		if event.Flushed != nil {
			close(event.Flushed)
		}
		if err != nil {
			return fmt.Errorf("save window observation: %w", err)
		}
		if event.Flushed != nil {
			return nil
		}
	}
	return fmt.Errorf("Windows watcher stopped without a final observation")
}

func setupLogger() (*os.File, error) {
	logDir, err := appdata.LogDir()
	if err != nil {
		return nil, err
	}

	err = os.MkdirAll(logDir, 0755)
	if err != nil {
		return nil, err
	}

	if err = cleanupOldLogs(logDir, 7); err != nil {
		return nil, err
	}

	logFile := filepath.Join(logDir, "mfeederd-"+time.Now().Format("2006-01-02")+".log")
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}

	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds | log.Lshortfile)

	return f, nil
}

func cleanupOldLogs(logDir string, retentionDays int) error {
	if retentionDays <= 0 {
		return nil
	}

	cutoff := time.Now().AddDate(0, 0, -retentionDays)

	entries, err := os.ReadDir(logDir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasPrefix(name, "mfeederd-") || !strings.HasSuffix(name, ".log") {
			continue
		}

		datePart := strings.TrimSuffix(strings.TrimPrefix(name, "mfeederd-"), ".log")
		logDate, err := time.Parse("2006-01-02", datePart)
		if err != nil {
			continue
		}

		if logDate.Before(cutoff) {
			if err := os.Remove(filepath.Join(logDir, name)); err != nil {
				return err
			}
		}
	}

	return nil
}
