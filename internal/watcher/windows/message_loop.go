//go:build windows

package windows

import (
	"fmt"
	"mfeeder/internal/watcher/core"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// All mutable tracking state belongs to the thread that installed the hooks.
type messageLoop struct {
	observations
	watcher      *WinWatcher
	enumCallback uintptr
	snapshot     []core.Window
	retryConnect time.Time
	started      bool
	stopping     bool
}

func (l *messageLoop) run(ready chan<- error) error {
	hwnd, cleanup, err := createHiddenWindow(syscall.NewCallback(l.windowProc))
	if err != nil {
		return err
	}
	defer func() {
		l.stopping = true
		cleanup()
	}()
	l.watcher.hwnd = hwnd

	ok, _, err := registerSession.Call(hwnd, 0)
	if ok == 0 {
		return fmt.Errorf("register session notifications: %w", err)
	}
	defer unregisterSession.Call(hwnd)

	power, _, err := registerPower.Call(hwnd, 0)
	if power == 0 {
		return fmt.Errorf("register power notifications: %w", err)
	}
	defer unregisterPower.Call(power)

	l.locked, l.disconnected, err = sessionState()
	if err != nil {
		return err
	}

	hookCallback := syscall.NewCallback(l.winEvent)
	for _, span := range [][2]uint32{
		{EventSystemForeground, EventSystemForeground},
		{EventSystemMinimizeStart, EventSystemMinimizeEnd},
		{EventObjectDestroy, EventObjectHide},
		{EventObjectNameChange, EventObjectNameChange},
	} {
		hook, _, err := setWinEventHook.Call(uintptr(span[0]), uintptr(span[1]), 0, hookCallback, 0, 0, 2)
		if hook == 0 {
			return fmt.Errorf("register WinEvent hook: %w", err)
		}
		defer procUnhookWinEvent.Call(hook)
	}
	// WM_TIMER retries a lost batch even when no further window events arrive.
	id, _, err := setTimer.Call(hwnd, 1, 250, 0)
	if id == 0 {
		return err
	}
	l.enumCallback = syscall.NewCallback(func(handle, unused uintptr) uintptr {
		if window := l.lookup(handle); window != nil {
			l.snapshot = append(l.snapshot, *window)
		}
		return 1
	})

	err = l.syncSnapshot()
	if err != nil {
		return err
	}
	l.started = true
	ready <- nil

	var m msg
	for {
		ret, _, err := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(ret) {
		case -1:
			return fmt.Errorf("GetMessageW: %w", err)
		case 0:
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func sessionState() (bool, bool, error) {
	// Prefix of WTSINFOEXW. Its Level1 union starts on an 8-byte boundary.
	var info *wtsInfoExHeader
	var size uint32
	ok, _, err := querySession.Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return false, false, fmt.Errorf("query session state: %w", err)
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	if info == nil || uintptr(size) < unsafe.Sizeof(*info) || info.level != 1 {
		return false, false, fmt.Errorf("invalid WTS session information")
	}
	return info.flags != 1, info.state != 0, nil // WTS_SESSIONSTATE_UNLOCK, WTSActive
}

func (l *messageLoop) reconnect() {
	locked, disconnected, err := sessionState()
	if err != nil || disconnected {
		l.updatePaused(&l.disconnected, true)
		l.retryConnect = time.Now().Add(time.Second)
		return
	}
	l.retryConnect = time.Time{}
	l.updatePaused(&l.locked, locked)
	l.updatePaused(&l.disconnected, false)
}

func (l *messageLoop) lookup(handle uintptr) *core.Window {
	if handle == 0 || !isOpenedWindow(handle) {
		return nil
	}
	w, err := getWindowInfo(handle)
	if err != nil || isExcluded(handle, w, l.watcher.Cfg) {
		return nil
	}
	return &w
}

func (l *messageLoop) enumerateWindows() ([]core.Window, uintptr, error) {
	l.snapshot = l.snapshot[:0]
	if ok, _, err := enumWindows.Call(l.enumCallback, 0); ok == 0 {
		return nil, 0, err
	}
	return l.snapshot, getForegroundHandle(), nil
}

func (l *messageLoop) winEvent(hook uintptr, event uint32, handle uintptr, object, child int32, thread, tick uint32) uintptr {
	if object != 0 || child != 0 {
		return 0
	}
	if !l.started || l.stopping {
		return 0
	}
	l.noteActivity(time.Now())
	if l.paused() || !l.gap.IsZero() {
		return 0
	}
	nowTick, _, _ := getTickCount.Call()
	// DWORD tick subtraction also handles the 49.7-day wrap.
	elapsedMs := max(0, int32(uint32(nowTick)-tick))
	at := time.Now().Add(-time.Duration(elapsedMs) * time.Millisecond)
	if at.Before(l.baseline) {
		return 0
	}
	if at.Before(l.lastEvent) {
		at = l.lastEvent
	}
	var changes []core.Change
	switch event {
	case EventObjectDestroy, EventObjectHide, EventSystemMinimizeStart:
		changes = l.tracker.Close(handle)
	case EventSystemForeground, EventObjectNameChange, EventObjectShow, EventSystemMinimizeEnd:
		window := l.lookup(handle)
		foreground := event == EventSystemForeground
		changes = l.tracker.Observe(handle, window, foreground)
	}
	if len(changes) > 0 {
		l.lastEvent = at
		l.send(core.WindowEvent{At: at, Changes: changes})
	}
	return 0
}

func (l *messageLoop) finish() {
	if l.stopping || !l.started {
		return
	}
	l.stopping = true
	at := time.Now()
	if !l.gap.IsZero() {
		at = l.gap
	}
	flushed := make(chan struct{})
	select {
	case l.out <- core.WindowEvent{At: at, ResetAt: at, Flushed: flushed}:
		select {
		case <-flushed:
		case <-l.watcher.done:
		}
	case <-l.watcher.done:
	}
	postQuitMessage.Call(0)
}

func (l *messageLoop) windowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if l.started && !l.stopping {
		l.noteActivity(time.Now())
	}
	switch message {
	case wmStopWatcher:
		if !l.stopping {
			l.stopping = true
			postQuitMessage.Call(0)
		}
		return 0
	case WmClose, WmDestroy:
		l.finish()
		return 0
	case WmEndsession:
		if wParam != 0 {
			l.finish()
		}
		return 0
	case WmSessionChange:
		if !l.started || l.stopping {
			return 0
		}
		switch wParam {
		case wtsConsoleDisconnect, wtsRemoteDisconnect:
			l.retryConnect = time.Time{}
			l.updatePaused(&l.disconnected, true)
		case wtsConsoleConnect, wtsRemoteConnect:
			l.reconnect()
		case wtsSessionLock:
			l.updatePaused(&l.locked, true)
		case wtsSessionUnlock:
			l.updatePaused(&l.locked, false)
		}
		return 0
	case WmPowerBroadcast:
		if !l.started || l.stopping {
			return 1
		}
		switch wParam {
		case pbtApmSuspend:
			l.updatePaused(&l.suspended, true)
		case pbtApmResumeSuspend, pbtApmResumeAutomatic:
			l.updatePaused(&l.suspended, false)
		}
		return 1
	case WmTimer:
		if wParam == 1 && l.started && !l.stopping {
			now := time.Now()
			if !l.retryConnect.IsZero() && !now.Before(l.retryConnect) {
				l.reconnect()
			}
			l.onTimer(now, l.watcher.Cfg)
		}
		return 0
	}
	ret, _, _ := defWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}
