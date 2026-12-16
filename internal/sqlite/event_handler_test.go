package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"mfeeder/internal/watcher/core"

	_ "modernc.org/sqlite"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	db.SetMaxOpenConns(1)

	if err = initSchema(db, ""); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Fatalf("close test db: %v", err)
		}
	})

	return db
}

func TestWindowOpenedAndFocusedAreIdempotent(t *testing.T) {
	db := newTestDB(t)
	at := time.Now()
	w := core.Window{Handle: 1, Pid: 10, Exe: "code", Title: "first"}
	opened := core.Change{Kind: core.WindowOpened, Window: w}
	focused := core.Change{Kind: core.WindowFocused, Window: w}

	applyAt(t, db, at, opened)
	applyAt(t, db, at.Add(time.Minute), opened, focused)
	applyAt(t, db, at.Add(2*time.Minute), focused)

	var count int
	err := db.QueryRow("select count(*) from window_intervals where active = 1").Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("expected one open and one focus interval, count=%d err=%v", count, err)
	}
	assertTotals(t, db, w, 2*time.Minute, time.Minute)
}

func TestWindowFocusedResetsPreviousFocus(t *testing.T) {
	db := newTestDB(t)
	at := time.Now()
	first := core.Window{Handle: 1, Pid: 10, Exe: "code", Title: "first"}
	second := core.Window{Handle: 2, Pid: 11, Exe: "go", Title: "second"}
	applyAt(t, db, at, core.Change{Kind: core.WindowFocused, Window: first})
	applyAt(t, db, at.Add(time.Minute), core.Change{Kind: core.WindowFocused, Window: second})

	err := ApplyEvent(context.Background(), db, core.WindowEvent{ResetAt: at.Add(2 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, db, first, 2*time.Minute, time.Minute)
	assertTotals(t, db, second, time.Minute, time.Minute)
	var active int
	err = db.QueryRow("select count(*) from window_intervals where active = 1").Scan(&active)
	if err != nil || active != 0 {
		t.Fatalf("active after close all: %d, %v", active, err)
	}
}

func TestWindowClosedAndReopened(t *testing.T) {
	db := newTestDB(t)
	at := time.Now()
	w := core.Window{Handle: 1, Pid: 10, Exe: "code", Title: "demo"}
	open := core.Change{Kind: core.WindowOpened, Window: w}
	closeWindow := core.Change{Kind: core.WindowClosed, Window: w}
	applyAt(t, db, at, closeWindow) // no matching window
	applyAt(t, db, at, open)
	applyAt(t, db, at.Add(time.Minute), closeWindow)
	applyAt(t, db, at.Add(2*time.Minute), closeWindow)
	applyAt(t, db, at.Add(time.Hour), open)
	applyAt(t, db, at.Add(time.Hour+time.Minute), closeWindow)
	assertTotals(t, db, w, 2*time.Minute, 0)
}

func TestCloseDoesNotWriteNegativeDurations(t *testing.T) {
	db := newTestDB(t)
	at := time.Now()
	w := core.Window{Handle: 1, Pid: 10, Exe: "code", Title: "demo"}
	applyAt(t, db, at, core.Change{Kind: core.WindowFocused, Window: w})
	err := ApplyEvent(context.Background(), db, core.WindowEvent{ResetAt: at.Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, db, w, 0, 0)
}

func TestStartupCleanMovesOnlyPreviousDaysToHistory(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	insertSession(t, db, 10, "old", "old title", yesterday, false, false, 100, 50)
	insertSession(t, db, 11, "new", "new title", today, true, true, 0, 0)

	if err := StartupClean(ctx, db); err != nil {
		t.Fatalf("startup clean: %v", err)
	}

	var historyCount int
	if err := db.QueryRowContext(ctx, "select count(*) from sessions_history where exe = 'old'").Scan(&historyCount); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if historyCount != 1 {
		t.Fatalf("expected old session in history, got %d", historyCount)
	}

	var currentCount int
	var opened bool
	var focused bool
	if err := db.QueryRowContext(ctx, "select count(*), opened, focused from sessions where exe = 'new'").
		Scan(&currentCount, &opened, &focused); err != nil {
		t.Fatalf("read current session: %v", err)
	}
	if currentCount != 1 || opened || focused {
		t.Fatalf("today session should remain but be closed, count=%d opened=%v focused=%v", currentCount, opened, focused)
	}
}

func TestStartupCleanArchivesConfirmedTotalsAndDiscardsUnknownTail(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	window := core.Window{Pid: 10, Exe: "old", Title: "old title"}

	insertSession(t, db, window.Pid, window.Exe, window.Title, yesterday, true, true, 100, 50)
	setSessionStartedAt(t, db, window, time.Now().Add(-time.Second))

	if err := StartupClean(ctx, db); err != nil {
		t.Fatalf("startup clean: %v", err)
	}

	var sessionCount int
	if err := db.QueryRowContext(ctx, "select count(*) from sessions").Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("old session should be removed from current sessions, got %d", sessionCount)
	}

	var openedMs int64
	var focusedMs int64
	if err := db.QueryRowContext(ctx, "select time_opened_ms, time_focused_ms from sessions_history where exe = ?", window.Exe).
		Scan(&openedMs, &focusedMs); err != nil {
		t.Fatalf("read history session: %v", err)
	}
	if openedMs != 100 || focusedMs != 50 {
		t.Fatalf("history should preserve confirmed totals, opened=%d focused=%d", openedMs, focusedMs)
	}
}

func TestGetDayReturnsSessionsMovedToHistory(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	yesterday := time.Now().AddDate(0, 0, -1)

	insertSession(t, db, 10, "code", "old project", yesterday.Format("2006-01-02"), false, false, 1200, 600)

	if err := StartupClean(ctx, db); err != nil {
		t.Fatalf("startup clean: %v", err)
	}

	report, err := GetDay(yesterday, db)
	if err != nil {
		t.Fatalf("get historical day: %v", err)
	}
	sessions := report.Sessions
	if len(sessions) != 1 {
		t.Fatalf("expected historical session, got %d: %#v", len(sessions), sessions)
	}
	if sessions[0].Exe != "code" || sessions[0].Title != "old project" || sessions[0].TimeOpened != 1200 || sessions[0].TimeFocused != 600 {
		t.Fatalf("unexpected historical session: %#v", sessions[0])
	}
}

func TestGetDayAggregatesAndOrdersSessions(t *testing.T) {
	db := newTestDB(t)
	day := time.Now()
	dayStr := day.Format("2006-01-02")
	insertSession(t, db, 10, "code", "project", dayStr, false, false, 400, 60)
	insertSession(t, db, 11, "browser", "docs", dayStr, false, false, 500, 10)
	insertSession(t, db, 12, "terminal", "shell", dayStr, false, false, 900, 10)
	insertSession(t, db, 13, "old", "old", "2026-07-01", false, false, 1000, 1000)

	report, err := GetDay(day, db)
	if err != nil {
		t.Fatalf("get day: %v", err)
	}
	sessions := report.Sessions
	if len(sessions) != 3 {
		t.Fatalf("expected 3 sessions, got %d: %#v", len(sessions), sessions)
	}
	if sessions[0].Exe != "code" || sessions[0].TimeOpened != 400 || sessions[0].TimeFocused != 60 {
		t.Fatalf("unexpected first aggregate: %#v", sessions[0])
	}
	if sessions[1].Exe != "terminal" || sessions[1].TimeOpened != 900 || sessions[1].TimeFocused != 10 {
		t.Fatalf("unexpected second aggregate: %#v", sessions[1])
	}
	if sessions[2].Exe != "browser" || sessions[2].TimeOpened != 500 || sessions[2].TimeFocused != 10 {
		t.Fatalf("unexpected third aggregate: %#v", sessions[2])
	}
}

func TestGetDayAggregatesSameWindowAcrossPIDs(t *testing.T) {
	db := newTestDB(t)
	day := time.Now()
	dayStr := day.Format("2006-01-02")
	insertSession(t, db, 10, "code", "same project", dayStr, false, false, 400, 60)
	insertSession(t, db, 11, "code", "same project", dayStr, false, false, 600, 40)

	report, err := GetDay(day, db)
	if err != nil {
		t.Fatalf("get day: %v", err)
	}
	sessions := report.Sessions
	if len(sessions) != 1 {
		t.Fatalf("expected one aggregate for same exe/title across pids, got %d: %#v", len(sessions), sessions)
	}
	if sessions[0].TimeOpened != 1000 || sessions[0].TimeFocused != 100 {
		t.Fatalf("unexpected aggregate: %#v", sessions[0])
	}
}

func insertSession(t *testing.T, db *sql.DB, pid int, exe, title, day string, opened, focused bool, openedMs, focusedMs int64) {
	t.Helper()

	now := time.Now().UnixMilli()
	_, err := db.Exec(`insert into sessions (hwnd, pid, exe, title, session_date,
		opened, focused, opened_started_at_ms, focused_started_at_ms, time_opened_ms, time_focused_ms)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pid, pid, exe, title, day, opened, focused, now, now, openedMs, focusedMs)
	if err != nil {
		t.Fatalf("update session: %v", err)
	}
}

func setSessionStartedAt(t *testing.T, db *sql.DB, window core.Window, startedAt time.Time) {
	t.Helper()

	_, err := db.Exec(
		`update sessions
		 set opened_started_at_ms = ?, focused_started_at_ms = ?
		 where pid = ? and exe = ? and title = ?`,
		startedAt.UnixMilli(), startedAt.UnixMilli(), window.Pid, window.Exe, window.Title,
	)
	if err != nil {
		t.Fatalf("set session started at: %v", err)
	}
}
