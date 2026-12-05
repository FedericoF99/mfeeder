package sqlite

import (
	"database/sql"
	"sort"
	"strings"
	"time"
)

type Session struct {
	Exe         string
	TimeOpened  int64
	TimeFocused int64
	Title       string
}

type DayReport struct {
	Sessions        []Session
	ExeOpened       map[string]int64
	HasLegacyTotals bool
}

func GetDay(t time.Time, db *sql.DB) (DayReport, error) {
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	end := start.AddDate(0, 0, 1)
	day := start.Format("2006-01-02")

	// One query keeps the legacy totals and intervals in the same read snapshot.
	rows, err := db.Query(`
		select exe, title, time_opened_ms, time_focused_ms, 0 as start_ms, 0 as end_ms, 0 as focused, 1 as legacy
		from sessions where session_date = ?1
		union all
		select exe, title, time_opened_ms, time_focused_ms, 0, 0, 0, 1
		from sessions_history where session_date = ?1
		union all
		select exe, title, 0, 0, max(start_ms, ?2), min(end_ms, ?3), focused, 0
		from window_intervals where start_ms < ?3 and end_ms > ?2
		order by start_ms, end_ms`, day, start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return DayReport{}, err
	}
	defer rows.Close()

	report := DayReport{ExeOpened: make(map[string]int64)}
	type windowTitle struct{ exe, title string }
	sessions := make(map[windowTitle]*Session)
	lastEnd := make(map[string]int64)

	for rows.Next() {
		var exe, title string
		var openedMs, focusedMs, startMs, endMs int64
		var focused, legacy bool
		err = rows.Scan(&exe, &title, &openedMs, &focusedMs, &startMs, &endMs, &focused, &legacy)
		if err != nil {
			return DayReport{}, err
		}

		exeKey := strings.ToLower(exe)
		key := windowTitle{exeKey, title}
		s := sessions[key]
		if s == nil {
			s = &Session{Exe: exe, Title: title}
			sessions[key] = s
		}

		switch {
		case legacy:
			report.HasLegacyTotals = true
			s.TimeOpened += openedMs
			s.TimeFocused += focusedMs
			report.ExeOpened[exeKey] += openedMs
		case focused:
			s.TimeFocused += endMs - startMs
		default:
			s.TimeOpened += endMs - startMs
			// Intervals arrive in start order. Only the portion after the
			// previous end adds to the time this executable was open.
			if previous, ok := lastEnd[exeKey]; ok && previous > startMs {
				startMs = previous
			}
			if endMs > startMs {
				report.ExeOpened[exeKey] += endMs - startMs
				lastEnd[exeKey] = endMs
			}
		}
	}
	if err = rows.Err(); err != nil {
		return DayReport{}, err
	}
	for _, s := range sessions {
		report.Sessions = append(report.Sessions, *s)
	}
	sort.Slice(report.Sessions, func(i, j int) bool {
		a, b := report.Sessions[i], report.Sessions[j]
		if a.TimeFocused != b.TimeFocused {
			return a.TimeFocused > b.TimeFocused
		}
		if a.TimeOpened != b.TimeOpened {
			return a.TimeOpened > b.TimeOpened
		}
		if a.Exe != b.Exe {
			return a.Exe < b.Exe
		}
		return a.Title < b.Title
	})
	return report, nil
}
