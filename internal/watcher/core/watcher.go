package core

import "time"

type Window struct {
	Handle uintptr
	Pid    int
	Exe    string
	Title  string
}

type WindowEventType string

const (
	WindowOpened  WindowEventType = "WINDOW_OPENED"
	WindowClosed  WindowEventType = "WINDOW_CLOSED"
	WindowFocused WindowEventType = "WINDOW_FOCUSED"
	FocusCleared  WindowEventType = "FOCUS_CLEARED"
)

type Change struct {
	Kind   WindowEventType
	Window Window
}

// A batch is one observation. A reset closes previous intervals at ResetAt,
// which can precede At if some events were lost before a fresh snapshot.
type WindowEvent struct {
	At      time.Time
	ResetAt time.Time
	Changes []Change
	// Acknowledge the final database flush before returning from WM_ENDSESSION.
	Flushed chan struct{}
}

type Watcher interface {
	Watch() (<-chan WindowEvent, error)
	Close()
}
