package core

// Tracker belongs to the Windows message thread. A destroy notification only
// carries a handle, so retain the metadata from the last accepted observation.
type Tracker struct {
	windows    map[uintptr]Window
	foreground uintptr
}

func (t *Tracker) Reset() {
	t.windows = make(map[uintptr]Window)
	t.foreground = 0
}

func (t *Tracker) Close(handle uintptr) []Change {
	if t.foreground == handle {
		t.foreground = 0
	}
	w, ok := t.windows[handle]
	if !ok {
		return nil
	}
	delete(t.windows, handle)
	return []Change{{WindowClosed, w}}
}

// Observe receives nil for an excluded or untrackable window. Foreground
// transitions must reach the tracker even when their destination is excluded.
func (t *Tracker) Observe(handle uintptr, window *Window, foreground bool) []Change {
	old, known := t.windows[handle]
	previous := t.foreground
	_, previousTracked := t.windows[previous]
	if foreground {
		t.foreground = handle
	}

	var changes []Change
	reused := known && window != nil && (old.Pid != window.Pid || old.Exe != window.Exe)
	if known && (window == nil || reused || old.Title != window.Title) {
		delete(t.windows, handle)
		changes = append(changes, Change{WindowClosed, old})
		known = false
		if reused && !foreground && previous == handle {
			t.foreground = 0
		}
	}
	if window == nil {
		if foreground && previousTracked && previous != handle {
			changes = append(changes, Change{Kind: FocusCleared})
		}
		return changes
	}

	t.windows[handle] = *window
	if t.foreground == handle && (!known || previous != handle) {
		changes = append(changes, Change{WindowFocused, *window})
	} else if !known {
		changes = append(changes, Change{WindowOpened, *window})
	}
	return changes
}
