package windows

import (
	"log"
	"mfeeder/internal/config"
	"time"

	"mfeeder/internal/watcher/core"
)

// Only the message thread updates the tracker. Consumers receive immutable
// batches, with both sides of every transition at the same event timestamp.
type observations struct {
	out                             chan<- core.WindowEvent
	enumerate                       func() ([]core.Window, uintptr, error)
	tracker                         core.Tracker
	gap, baseline, lastEvent        time.Time
	locked, suspended, disconnected bool
	lastCheckpoint                  time.Time
	lastConfigCheck                 time.Time
	configError                     string
	lastActivity                    time.Time
}

func (l *observations) syncSnapshot() error {
	at := time.Now()
	var snapshot []core.Window
	var foreground uintptr
	if !l.paused() {
		var err error
		snapshot, foreground, err = l.enumerate()
		if err != nil {
			return err
		}
	}
	l.tracker.Reset()
	l.tracker.Observe(foreground, nil, true)
	var changes []core.Change
	for i := range snapshot {
		w := &snapshot[i]
		changes = append(changes, l.tracker.Observe(w.Handle, w, false)...)
	}
	reset := l.gap
	if reset.IsZero() {
		reset = at
	}
	if l.send(core.WindowEvent{At: at, ResetAt: reset, Changes: changes}) {
		l.gap = time.Time{}
		l.baseline = at.Truncate(time.Millisecond)
		l.lastEvent = l.baseline
		l.lastCheckpoint = at
		l.lastActivity = at
	}
	return nil
}

func (l *observations) send(event core.WindowEvent) bool {
	select {
	case l.out <- event:
		return true
	default:
		if l.gap.IsZero() {
			l.gap = event.At
			log.Print("window event queue full; scheduling a fresh snapshot")
		}
		return false
	}
}

func (l *observations) paused() bool {
	return l.locked || l.suspended || l.disconnected
}

func (l *observations) updatePaused(flag *bool, value bool) {
	paused := l.paused()
	*flag = value
	if paused == l.paused() {
		return
	}
	if l.gap.IsZero() {
		l.gap = time.Now()
	}
	l.recover()
}

func (l *observations) recover() {
	if l.gap.IsZero() || len(l.out) == cap(l.out) {
		return
	}
	if err := l.syncSnapshot(); err != nil {
		log.Printf("window snapshot failed: %v", err)
	}
}

func (l *observations) checkpoint(now time.Time) {
	if l.paused() || !l.gap.IsZero() {
		return
	}
	if now.Sub(l.lastCheckpoint) < 30*time.Second {
		return
	}

	if l.send(core.WindowEvent{At: now}) {
		l.lastCheckpoint = now
		l.lastEvent = now
	}
}

// If Windows stops delivering messages (for example during sleep), the
// recorder cannot confirm what happened between the two observations.
func (l *observations) noteActivity(now time.Time) {
	if !l.lastActivity.IsZero() && now.UnixMilli()-l.lastActivity.UnixMilli() > 5000 &&
		!l.paused() && l.gap.IsZero() {
		l.gap = l.lastActivity
	}
	l.lastActivity = now
}

func (l *observations) onTimer(now time.Time, cfg *config.Conf) {
	if now.Sub(l.lastConfigCheck) >= 2*time.Second {
		l.lastConfigCheck = now
		changed, err := cfg.Reload()
		if err != nil {
			if l.configError != err.Error() {
				log.Printf("reload exclusions: %v", err)
				l.configError = err.Error()
			}
		} else {
			l.configError = ""
			if changed && l.gap.IsZero() {
				l.gap = now
			}
		}
	}
	l.recover()
	l.checkpoint(now)
}
