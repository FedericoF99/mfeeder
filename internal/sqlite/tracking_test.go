package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"mfeeder/internal/watcher/core"
)

func applyAt(t *testing.T, db *sql.DB, at time.Time, changes ...core.Change) {
	t.Helper()
	if err := ApplyEvent(context.Background(), db, core.WindowEvent{At: at, Changes: changes}); err != nil {
		t.Fatal(err)
	}
}

func assertTotals(t *testing.T, db *sql.DB, w core.Window, opened, focused time.Duration) {
	t.Helper()
	row := db.QueryRow(`select sum(case when focused = 0 then end_ms-start_ms else 0 end),
		sum(case when focused = 1 then end_ms-start_ms else 0 end)
		from window_intervals where hwnd = ? and pid = ? and title = ?`, int64(w.Handle), w.Pid, w.Title)

	var openedMs, focusedMs int64
	err := row.Scan(&openedMs, &focusedMs)
	if err != nil {
		t.Fatal(err)
	}
	if openedMs != opened.Milliseconds() || focusedMs != focused.Milliseconds() {
		t.Fatalf("window %d %q: opened/focused = %d/%d ms, want %v/%v", w.Handle, w.Title, openedMs, focusedMs, opened, focused)
	}
}

func TestTrackingTransitions(t *testing.T) {
	db := newTestDB(t)
	var tracker core.Tracker
	tracker.Reset()
	a := core.Window{Handle: 1, Pid: 10, Exe: "IDE", Title: "A"}
	twin := a
	twin.Handle = 2
	b := a
	b.Title = "B"
	start := time.Now().Truncate(time.Hour)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	applyAt(t, db, at(0), tracker.Observe(a.Handle, &a, true)...)
	applyAt(t, db, at(1), tracker.Observe(twin.Handle, &twin, false)...)
	applyAt(t, db, at(2), tracker.Observe(a.Handle, &b, false)...) // rename while focused
	applyAt(t, db, at(3), tracker.Observe(3, nil, true)...)        // excluded browser
	applyAt(t, db, at(4), tracker.Close(twin.Handle)...)           // handle alone
	applyAt(t, db, at(5), tracker.Close(twin.Handle)...)           // duplicate
	applyAt(t, db, at(6), tracker.Observe(b.Handle, &b, true)...)
	applyAt(t, db, at(7), tracker.Close(b.Handle)...)             // minimize
	applyAt(t, db, at(9), tracker.Observe(b.Handle, &b, true)...) // refocus without SHOW
	applyAt(t, db, at(10), tracker.Close(b.Handle)...)
	assertTotals(t, db, a, 2*time.Minute, 2*time.Minute)
	assertTotals(t, db, twin, 3*time.Minute, 0)
	assertTotals(t, db, b, 6*time.Minute, 3*time.Minute)

	reused := core.Window{Handle: a.Handle, Pid: 22, Exe: "app", Title: "B"}
	applyAt(t, db, at(11), tracker.Observe(reused.Handle, &reused, false)...)
	applyAt(t, db, at(12), tracker.Close(reused.Handle)...)
	assertTotals(t, db, reused, time.Minute, 0)
	assertTotals(t, db, b, 6*time.Minute, 3*time.Minute)
}

func TestShutdownAndRestartDoesNotCountNight(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	shutdown := time.Date(2026, 11, 19, 11, 27, 0, 0, time.Local)
	restart := time.Date(2026, 11, 20, 9, 33, 0, 0, time.Local)
	w := core.Window{Handle: 1, Pid: 1, Exe: "demo", Title: "A"}
	applyAt(t, db, shutdown.Add(-time.Hour), core.Change{Kind: core.WindowFocused, Window: w})
	// The final event may be processed much later than its timestamp.
	if err := ApplyEvent(ctx, db, core.WindowEvent{At: shutdown, ResetAt: shutdown}); err != nil {
		t.Fatal(err)
	}
	if err := startupCleanAt(ctx, db, restart); err != nil {
		t.Fatal(err)
	}
	report, err := GetDay(shutdown, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Sessions) != 1 || report.Sessions[0].TimeOpened != time.Hour.Milliseconds() || report.Sessions[0].TimeFocused != time.Hour.Milliseconds() {
		t.Fatalf("after overnight restart: %+v", report.Sessions)
	}
}

func TestRecoverySnapshotOmitsUnobservedGap(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	at := time.Now()
	w := core.Window{Handle: 2, Pid: 3, Exe: "IDE", Title: "A"}
	change := core.Change{Kind: core.WindowFocused, Window: w}
	applyAt(t, db, at, change)
	resume := at.Add(time.Hour)
	event := core.WindowEvent{ResetAt: at.Add(time.Minute), At: resume, Changes: []core.Change{change}}
	if err := ApplyEvent(ctx, db, event); err != nil {
		t.Fatal(err)
	}
	applyAt(t, db, resume.Add(time.Minute), core.Change{Kind: core.WindowClosed, Window: w})
	assertTotals(t, db, w, 2*time.Minute, 2*time.Minute)
}

func TestMigrationPreservesLegacyWindowAndTotals(t *testing.T) {
	for _, journalMode := range []string{"delete", "wal"} {
		t.Run(journalMode, func(t *testing.T) {
			checkMigrationPreservesLegacyWindowAndTotals(t, journalMode)
		})
	}
}

func checkMigrationPreservesLegacyWindowAndTotals(t *testing.T, journalMode string) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "mfeeder.db")
	db, err := sql.Open("sqlite", path+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = initSchema(db, path); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("pragma journal_mode = " + journalMode); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`pragma user_version = 0; drop table window_intervals; drop index pid_index; alter table sessions drop column hwnd;
	create unique index pid_index on sessions(pid,exe,title);
	insert into sessions (pid,exe,title,time_opened_ms,time_focused_ms,opened_started_at_ms,focused_started_at_ms,opened,focused,session_date)
	values (3,'IDE','A',100,50,1,1,1,1,'2025-01-01')`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := initSchema(db, path); err != nil {
			t.Fatal(err)
		}
	}
	if err := StartupClean(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var opened, focused int
	if err := db.QueryRow("select time_opened_ms,time_focused_ms from sessions_history").Scan(&opened, &focused); err != nil {
		t.Fatal(err)
	}
	if opened != 100 || focused != 50 {
		t.Fatalf("migrated totals %d/%d", opened, focused)
	}
	backups, err := filepath.Glob(filepath.Join(dir, "mfeeder.db.schema0-*.bak"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one pre-migration backup, found %v: %v", backups, err)
	}
	backup, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	if err := backup.QueryRow("pragma user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("backup schema version = %d, err = %v", version, err)
	}
	if err := backup.QueryRow("select time_opened_ms,time_focused_ms from sessions").Scan(&opened, &focused); err != nil {
		t.Fatal(err)
	}
	if opened != 100 || focused != 50 {
		t.Fatalf("backup totals %d/%d", opened, focused)
	}
}

func TestFailedTransitionRollsBackBothSides(t *testing.T) {
	db := newTestDB(t)
	a := core.Window{Handle: 1, Pid: 2, Exe: "IDE", Title: "A"}
	at := time.Now()
	applyAt(t, db, at, core.Change{Kind: core.WindowFocused, Window: a})
	_, err := db.Exec("create trigger fail_open before insert on window_intervals begin select raise(abort,'write failed'); end")
	if err != nil {
		t.Fatal(err)
	}
	b := a
	b.Title = "B"
	event := core.WindowEvent{
		At: at.Add(time.Minute),
		Changes: []core.Change{
			{Kind: core.WindowClosed, Window: a},
			{Kind: core.WindowFocused, Window: b},
		},
	}
	err = ApplyEvent(context.Background(), db, event)
	if err == nil {
		t.Fatal("expected failed transaction")
	}
	var focused bool
	if err := db.QueryRow("select active from window_intervals where focused=1 and title='A'").Scan(&focused); err != nil || !focused {
		t.Fatalf("original focus after rollback: %t, %v", focused, err)
	}
}

func TestApplyEventWithBusyDatabase(t *testing.T) {
	for _, lock := range []string{"begin immediate", "begin"} {
		t.Run(lock, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "tracking.db")+"?_txlock=immediate")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := initSchema(db, ""); err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := conn.ExecContext(ctx, lock); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := conn.QueryRowContext(ctx, "select count(*) from window_intervals").Scan(&count); err != nil {
				t.Fatal(err)
			}
			w := core.Window{Handle: 1, Pid: 2, Exe: "IDE", Title: "A"}
			event := core.WindowEvent{At: time.Now(), Changes: []core.Change{{Kind: core.WindowFocused, Window: w}}}
			short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			err = ApplyEvent(short, db, event)
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected lock deadline, got %v", err)
			}

			ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- ApplyEvent(ctx, db, event) }()
			select {
			case err := <-result:
				t.Fatalf("save returned while the database was busy: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
			if _, err := conn.ExecContext(ctx, "rollback"); err != nil {
				t.Fatal(err)
			}
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("select count(*) from window_intervals where active and start_ms=?", event.At.UnixMilli()).Scan(&count); err != nil || count != 2 {
				t.Fatalf("saved intervals: %d, %v", count, err)
			}
		})
	}
}
