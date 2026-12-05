package windows

import (
	"mfeeder/internal/config"
	"slices"
	"testing"
	"time"

	"mfeeder/internal/watcher/core"
)

func TestQueueOverflowResetsAtFirstLoss(t *testing.T) {
	out := make(chan core.WindowEvent, 1)
	w := core.Window{Handle: 1, Pid: 2, Exe: "IDE", Title: "A"}
	stream := observations{out: out, enumerate: func() ([]core.Window, uintptr, error) { return []core.Window{w}, w.Handle, nil }}
	if err := stream.syncSnapshot(); err != nil {
		t.Fatal(err)
	}
	lost := time.Now()
	if stream.send(core.WindowEvent{At: lost}) {
		t.Fatal("queue should be full")
	}
	stream.recover() // still full
	<-out
	stream.recover()
	e := <-out
	if !e.ResetAt.Equal(lost) || e.At.Before(lost) || !stream.gap.IsZero() || len(e.Changes) != 1 || e.Changes[0].Kind != core.WindowFocused {
		t.Fatalf("inconsistent recovery: %+v", e)
	}
}

func TestUnlockWhileSuspendedWaitsForResume(t *testing.T) {
	out := make(chan core.WindowEvent, 4)
	calls := 0
	stream := observations{out: out, enumerate: func() ([]core.Window, uintptr, error) {
		calls++
		return []core.Window{{Handle: 1}}, 1, nil
	}}
	stream.updatePaused(&stream.locked, true)
	paused := <-out
	if len(paused.Changes) != 0 || paused.ResetAt.IsZero() {
		t.Fatal("lock must end active intervals")
	}
	stream.updatePaused(&stream.suspended, true)
	stream.updatePaused(&stream.locked, false)
	if len(out) != 0 || calls != 0 {
		t.Fatal("resumed on unlock while still suspended")
	}
	stream.updatePaused(&stream.suspended, false)
	resumed := <-out
	if calls != 1 || len(resumed.Changes) != 1 || resumed.Changes[0].Kind != core.WindowFocused {
		t.Fatalf("resume should take a fresh snapshot: %+v", resumed)
	}
}

func TestSnapshotRemembersExcludedForeground(t *testing.T) {
	out := make(chan core.WindowEvent, 1)
	stream := observations{out: out, enumerate: func() ([]core.Window, uintptr, error) { return nil, 7, nil }}
	if err := stream.syncSnapshot(); err != nil {
		t.Fatal(err)
	}
	// Same foreground window changes from an excluded title to a tracked one.
	w := core.Window{Handle: 7, Pid: 5, Title: "Document"}
	changes := stream.tracker.Observe(w.Handle, &w, false)
	if len(changes) != 1 || changes[0].Kind != core.WindowFocused {
		t.Fatalf("lost foreground on title change: %+v", changes)
	}
}

func TestCheckpointIncludesOnlyObservedTime(t *testing.T) {
	out := make(chan core.WindowEvent, 4)
	start := time.Now()
	stream := observations{out: out, lastCheckpoint: start, lastActivity: start}
	stream.checkpoint(start.Add(29 * time.Second))
	if len(out) != 0 {
		t.Fatal("premature checkpoint")
	}
	confirmed := start.Add(30 * time.Second)
	stream.checkpoint(confirmed)
	if event := <-out; !event.At.Equal(confirmed) || !event.ResetAt.IsZero() {
		t.Fatalf("invalid checkpoint: %+v", event)
	}

	stream.lastActivity = confirmed
	stream.noteActivity(confirmed.Add(time.Hour))
	stream.checkpoint(confirmed.Add(time.Hour))
	if !stream.gap.Equal(confirmed) || len(out) != 0 {
		t.Fatal("checkpoint crossed an unobserved gap")
	}
}

func TestReloadExclusionsStopsActiveWindow(t *testing.T) {
	t.Setenv("MFEEDER_DATA_DIR", t.TempDir())
	cfg, err := config.LoadConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan core.WindowEvent, 4)
	w := core.Window{Handle: 7, Pid: 3, Exe: "demo", Title: "Quarterly Review"}
	stream := observations{out: out, enumerate: func() ([]core.Window, uintptr, error) {
		if cfg.ExcludesExe(w.Exe) || slices.Contains(cfg.Exclusions(), w.Title) {
			return nil, w.Handle, nil
		}
		return []core.Window{w}, w.Handle, nil
	}}
	if err := stream.syncSnapshot(); err != nil {
		t.Fatal(err)
	}
	<-out
	if err := config.AddExclusion("Quarterly Review"); err != nil {
		t.Fatal(err)
	}
	stream.onTimer(time.Now(), cfg)
	event := <-out
	if event.ResetAt.IsZero() || len(event.Changes) != 0 {
		t.Fatalf("active excluded title was not closed: %+v", event)
	}
	if err := config.RmExclusion("Quarterly Review"); err != nil {
		t.Fatal(err)
	}
	stream.lastConfigCheck = time.Time{}
	stream.onTimer(time.Now(), cfg)
	event = <-out
	if len(event.Changes) != 1 || event.Changes[0].Kind != core.WindowFocused {
		t.Fatalf("expected fresh focus after removal: %+v", event)
	}
}

func TestDisconnectedSessionWaitsForActiveDesktop(t *testing.T) {
	out := make(chan core.WindowEvent, 4)
	stream := observations{out: out, enumerate: func() ([]core.Window, uintptr, error) {
		return []core.Window{{Handle: 1}}, 1, nil
	}}
	stream.updatePaused(&stream.disconnected, true)
	if event := <-out; event.ResetAt.IsZero() || len(event.Changes) != 0 {
		t.Fatalf("disconnect failed to close windows: %+v", event)
	}
	stream.updatePaused(&stream.locked, true)
	stream.updatePaused(&stream.locked, false)
	stream.checkpoint(time.Now().Add(time.Hour))
	if len(out) != 0 {
		t.Fatal("recorded time while disconnected")
	}
	stream.updatePaused(&stream.locked, true)
	stream.updatePaused(&stream.disconnected, false)
	if len(out) != 0 {
		t.Fatal("reopened a locked desktop on reconnect")
	}
	stream.updatePaused(&stream.locked, false)
	if event := <-out; len(event.Changes) != 1 || event.Changes[0].Kind != core.WindowFocused {
		t.Fatalf("unlock failed to restore focus: %+v", event)
	}
}
