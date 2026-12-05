package sqlite

import (
	"context"
	"mfeeder/internal/watcher/core"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestConfirmedIntervalAcrossMidnightAndRestart(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	midnight := time.Date(2026, 11, 20, 0, 0, 0, 0, time.Local)
	w := core.Window{Handle: 1, Pid: 1, Exe: "demo", Title: "A"}
	start := midnight.Add(-10 * time.Minute)
	applyAt(t, db, start, core.Change{Kind: core.WindowFocused, Window: w})
	applyAt(t, db, midnight.Add(10*time.Minute)) // periodic checkpoint

	checkDays := func() {
		t.Helper()
		for _, day := range []time.Time{start, midnight} {
			report, err := GetDay(day, db)
			if err != nil {
				t.Fatal(err)
			}
			want := (10 * time.Minute).Milliseconds()
			if len(report.Sessions) != 1 || report.HasLegacyTotals || report.Sessions[0].TimeOpened != want || report.Sessions[0].TimeFocused != want || report.ExeOpened["demo"] != want {
				t.Fatalf("%s: expected ten minutes, got %+v", day, report)
			}
		}
	}
	checkDays() // both days already readable while the session is active
	if err := startupCleanAt(ctx, db, midnight.AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	checkDays()
}

func TestDayUsesLocalDSTBoundaries(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		month      time.Month
		day, hours int
	}{
		{time.March, 29, 23}, {time.October, 25, 25},
	} {
		db := newTestDB(t)
		day := time.Date(2026, tc.month, tc.day, 0, 0, 0, 0, loc)
		w := core.Window{Handle: 1, Pid: 1, Exe: "clock", Title: "A"}
		applyAt(t, db, day.Add(-time.Hour), core.Change{Kind: core.WindowFocused, Window: w})
		applyAt(t, db, day.AddDate(0, 0, 1).Add(time.Hour), core.Change{Kind: core.WindowClosed, Window: w})
		report, err := GetDay(day, db)
		if err != nil {
			t.Fatal(err)
		}
		want := (time.Duration(tc.hours) * time.Hour).Milliseconds()
		if report.ExeOpened["clock"] != want || len(report.Sessions) != 1 || report.Sessions[0].TimeFocused != want {
			t.Fatalf("%s: expected %d hours, got %+v", day, tc.hours, report)
		}
	}
}

func TestDayUnionsOverlappingWindowsAndKeepsLegacyTotals(t *testing.T) {
	db := newTestDB(t)
	day := time.Date(2026, 11, 20, 9, 0, 0, 0, time.Local)
	first := core.Window{Handle: 1, Pid: 1, Exe: "demo", Title: "A"}
	second := core.Window{Handle: 2, Pid: 1, Exe: "Demo", Title: "B"}
	third := core.Window{Handle: 3, Pid: 1, Exe: "DEMO", Title: "A"}
	applyAt(t, db, day, core.Change{Kind: core.WindowFocused, Window: first})
	applyAt(t, db, day.Add(30*time.Minute), core.Change{Kind: core.WindowFocused, Window: second})
	applyAt(t, db, day.Add(40*time.Minute), core.Change{Kind: core.WindowOpened, Window: third})
	applyAt(t, db, day.Add(50*time.Minute), core.Change{Kind: core.WindowClosed, Window: third})
	applyAt(t, db, day.Add(time.Hour), core.Change{Kind: core.WindowClosed, Window: first})
	applyAt(t, db, day.Add(90*time.Minute), core.Change{Kind: core.WindowClosed, Window: second})
	report, err := GetDay(day, db)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExeOpened["demo"] != (90*time.Minute).Milliseconds() || report.HasLegacyTotals {
		t.Fatalf("expected 90 minutes: %+v", report)
	}
	if len(report.Sessions) != 2 || report.Sessions[0].Title != "B" || report.Sessions[1].TimeOpened != (70*time.Minute).Milliseconds() {
		t.Fatalf("per-title totals: %+v", report.Sessions)
	}

	insertSession(t, db, 100, "demo", "old", day.Format("2006-01-02"), false, false, 1000, 500)
	report, err = GetDay(day, db)
	if err != nil {
		t.Fatal(err)
	}
	if !report.HasLegacyTotals || report.ExeOpened["demo"] != (90*time.Minute).Milliseconds()+1000 {
		t.Fatalf("mixed legacy/interval day: %+v", report)
	}
}
