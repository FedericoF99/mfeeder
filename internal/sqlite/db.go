package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"mfeeder/internal/appdata"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

const schema = `
	CREATE TABLE IF NOT EXISTS sessions
	(
		id integer primary key autoincrement,
		
		hwnd integer not null default 0,
		pid integer not null,
		exe text not null,
		title text not null,
		
		time_opened_ms integer not null,
		time_focused_ms integer not null,
		
		opened_started_at_ms integer not null,
		focused_started_at_ms integer not null,
		
		opened boolean not null,
		focused boolean not null,
	
		session_date text not null
	);

	create index if not exists pid_date_index on sessions(pid, session_date);
	
	CREATE TABLE IF NOT EXISTS sessions_history
	(
		id integer primary key autoincrement,
		
		exe text not null,
		title text not null,
		
		time_opened_ms integer not null,
		time_focused_ms integer not null,
	
		session_date text not null
	);
	create index if not exists date_index on sessions_history(session_date);
	CREATE TABLE IF NOT EXISTS window_intervals
	(
		id integer primary key,
		hwnd integer not null,
		pid integer not null,
		exe text not null,
		title text not null,
		focused boolean not null,
		start_ms integer not null,
		end_ms integer not null check(end_ms >= start_ms),
		active boolean not null
	);
	create unique index if not exists active_window_index
		on window_intervals(hwnd, pid, exe, title, focused) where active = 1;
	create unique index if not exists active_focus_index
		on window_intervals(focused) where active = 1 and focused = 1;
	create index if not exists interval_end_index on window_intervals(end_ms);
`

func Init() (*sql.DB, error) {
	dbPath, err := appdata.DbFile()
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(2500)&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("database init failed: %v", err)
	}

	// Once migrated, a report only needs a read connection.
	var version int
	err = db.QueryRow("pragma user_version").Scan(&version)
	if err == nil && version != schemaVersion {
		err = initSchema(db, dbPath)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Older databases used the mutable title and PID alone as the unique key.
// Keep those rows under handle zero and preserve their accumulated totals.
func initSchema(db *sql.DB, dbPath string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	err = tx.QueryRow("pragma user_version").Scan(&version)
	if err != nil {
		return err
	}
	if version == schemaVersion {
		return tx.Commit()
	}
	if version != 0 {
		return fmt.Errorf("unsupported database version %d", version)
	}
	if dbPath != "" {
		var hasLegacySchema bool
		err = tx.QueryRow(`select exists(select 1 from sqlite_schema
			where type = 'table' and name in ('sessions', 'sessions_history'))`).Scan(&hasLegacySchema)
		if err != nil {
			return err
		}
		if hasLegacySchema {
			if err = backupBeforeMigration(db, dbPath); err != nil {
				return fmt.Errorf("back up database before migration: %w", err)
			}
		}
	}

	_, err = tx.Exec(schema)
	if err != nil {
		return err
	}

	row := tx.QueryRow(`select exists(select 1 from pragma_table_info('sessions') where name = 'hwnd')`)
	var hasHandle bool
	err = row.Scan(&hasHandle)
	if err != nil {
		return err
	}
	if !hasHandle {
		_, err = tx.Exec(`alter table sessions add column hwnd integer not null default 0;
			drop index if exists pid_index`)
		if err != nil {
			return err
		}
	}

	_, err = tx.Exec(`create unique index if not exists pid_index on sessions(hwnd, pid, exe, title);
		pragma user_version = 1`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func backupBeforeMigration(db *sql.DB, dbPath string) error {
	file, err := os.CreateTemp(filepath.Dir(dbPath), filepath.Base(dbPath)+".schema0-*.bak")
	if err != nil {
		return err
	}
	backupPath := file.Name()
	if err = file.Close(); err == nil {
		// Use a second connection for the snapshot while the migration transaction
		// holds the write lock. SQLite includes committed changes still in the WAL.
		_, err = db.Exec("vacuum main into ?", backupPath)
	}
	if err != nil {
		_ = os.Remove(backupPath)
	}
	return err
}

func StartupClean(ctx context.Context, db *sql.DB) error {
	return startupCleanAt(ctx, db, time.Now())
}

func startupCleanAt(ctx context.Context, db *sql.DB, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The end of an active interval is the last confirmed observation.
	_, err = tx.ExecContext(ctx, "update window_intervals set active = 0 where active = 1")
	if err != nil {
		return err
	}

	// After a crash there is no evidence for when an open interval ended.
	if _, err := tx.ExecContext(ctx, `update sessions set opened = 0, focused = 0,
		opened_started_at_ms = 0, focused_started_at_ms = 0 where opened or focused`); err != nil {
		return err
	}
	if err := moveToHistory(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func moveToHistory(ctx context.Context, tx *sql.Tx, now time.Time) error {
	day := now.Format("2006-01-02")

	iRes, err := tx.ExecContext(ctx, `insert into sessions_history (exe, title, time_opened_ms, time_focused_ms, session_date) 
		select exe, title, time_opened_ms, time_focused_ms, session_date from sessions where date(session_date) < date(?) order by date(session_date), id`, day)
	if err != nil {
		return err
	}

	sRes := tx.QueryRowContext(ctx, "select count(id) from sessions where date(session_date) < date(?)", day)

	var count int64
	if err = sRes.Scan(&count); err != nil {
		return err
	}

	if r, er := iRes.RowsAffected(); er != nil {
		return er
	} else if r != count {
		return fmt.Errorf("rows affected mismatch")
	}

	_, err = tx.ExecContext(ctx, "delete from sessions where date(session_date) < date(?)", day)
	if err != nil {
		return err
	}

	return nil
}
