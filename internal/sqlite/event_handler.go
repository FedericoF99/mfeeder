package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mfeeder/internal/watcher/core"
	"time"

	driver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const openInterval = `
	insert into window_intervals (hwnd, pid, exe, title, focused, start_ms, end_ms, active)
	values (?1, ?2, ?3, ?4, ?5, ?6, ?6, 1)
	on conflict(hwnd, pid, exe, title, focused) where active = 1 do nothing`

func ApplyEvent(ctx context.Context, db *sql.DB, event core.WindowEvent) error {
	for {
		err := applyEvent(ctx, db, event)
		var dbErr *driver.Error
		if !errors.As(err, &dbErr) || dbErr.Code()&0xff != sqlite3.SQLITE_BUSY {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func applyEvent(ctx context.Context, db *sql.DB, event core.WindowEvent) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Checkpoints and transitions confirm the preceding state. A snapshot
	// after lost events closes it at the beginning of the gap.
	until := event.At
	reset := !event.ResetAt.IsZero()
	if reset {
		until = event.ResetAt
	}
	_, err = tx.ExecContext(ctx, `update window_intervals set end_ms = max(end_ms, ?), active = ?
		where active = 1`, until.UnixMilli(), !reset)
	if err != nil {
		return err
	}

	for _, change := range event.Changes {
		err = applyChange(ctx, tx, event.At.UnixMilli(), change)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func applyChange(ctx context.Context, tx *sql.Tx, at int64, change core.Change) error {
	w := change.Window
	const windowKey = "hwnd = ? and pid = ? and exe = ? and title = ?"
	const endFocus = "update window_intervals set active = 0 where active = 1 and focused = 1"

	switch change.Kind {
	case core.WindowClosed:
		_, err := tx.ExecContext(ctx, "update window_intervals set active = 0 where active = 1 and "+windowKey,
			int64(w.Handle), w.Pid, w.Exe, w.Title)
		return err
	case core.FocusCleared:
		_, err := tx.ExecContext(ctx, endFocus)
		return err
	case core.WindowFocused:
		_, err := tx.ExecContext(ctx, endFocus+" and not ("+windowKey+")", int64(w.Handle), w.Pid, w.Exe, w.Title)
		if err != nil {
			return err
		}
	case core.WindowOpened:
	default:
		return fmt.Errorf("unknown window event %q", change.Kind)
	}

	_, err := tx.ExecContext(ctx, openInterval, int64(w.Handle), w.Pid, w.Exe, w.Title, false, at)
	if err != nil {
		return err
	}
	if change.Kind == core.WindowFocused {
		_, err = tx.ExecContext(ctx, openInterval, int64(w.Handle), w.Pid, w.Exe, w.Title, true, at)
	}
	return err
}
