//go:build windows

package windows

import (
	"log"
	"mfeeder/internal/config"
	"mfeeder/internal/watcher/core"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"unsafe"
)

type WinWatcher struct {
	Cfg  *config.Conf
	hwnd uintptr
	done chan struct{}
	wg   sync.WaitGroup
}

func (w *WinWatcher) Watch() (<-chan core.WindowEvent, error) {
	out := make(chan core.WindowEvent, 64)
	w.done = make(chan struct{})
	ready := make(chan error, 1)
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(out)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		loop := messageLoop{watcher: w}
		loop.out = out
		loop.enumerate = loop.enumerateWindows

		err := loop.run(ready)
		if err != nil {
			if !loop.started {
				ready <- err
			} else {
				log.Printf("Windows watcher: %v", err)
			}
		}
	}()

	err := <-ready
	return out, err
}

// Close can also abort a pending flush if the database consumer failed.
func (w *WinWatcher) Close() {
	close(w.done)
	postMessageW.Call(w.hwnd, wmStopWatcher, 0, 0)
	w.wg.Wait()
}

func createHiddenWindow(wProc uintptr) (uintptr, func(), error) {
	// handle to the current module
	hInstance, _, err := getModuleHandleW.Call(0)
	if hInstance == 0 {
		return 0, nil, err
	}

	windowName, err := syscall.UTF16PtrFromString("MFeeder Hidden Window")
	if err != nil {
		return 0, nil, err
	}

	className, err := syscall.UTF16PtrFromString("MFeederClass")
	if err != nil {
		return 0, nil, err
	}

	w := wndclassex{
		size:      uint32(unsafe.Sizeof(wndclassex{})),
		wndProc:   wProc,
		instance:  hInstance,
		className: className,
	}

	atom, _, err := registerClassExW.Call(uintptr(unsafe.Pointer(&w)))
	if atom == 0 {
		return 0, nil, err
	}

	hwnd, _, err := createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowName)),
		uintptr(WsOverlapped), 0, 0, 0, 0, 0, 0, hInstance, 0)

	unregister := func() {
		unregisterClass.Call(uintptr(unsafe.Pointer(className)), hInstance)
	}
	if hwnd == 0 {
		unregister()
		return 0, nil, err
	}
	cleanup := func() {
		destroyWindow.Call(hwnd)
		unregister()
	}

	return hwnd, cleanup, nil
}

func isExcluded(hwnd uintptr, window core.Window, cfg *config.Conf) bool {
	if window.Title == "" {
		return true
	}

	exclusions := cfg.Exclusions()
	if slices.Contains(exclusions, window.Title) {
		return true
	}
	if cfg.ExcludesExe(window.Exe) {
		return true
	}

	class, err := getClassName(hwnd)
	if err != nil {
		return true
	}
	if slices.Contains(exclusions, class) {
		return true
	}

	return false
}
