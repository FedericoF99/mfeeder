//go:build windows

package windows

import (
	"strings"
	"unsafe"

	"mfeeder/internal/watcher/core"

	"golang.org/x/sys/windows"
)

func isOpenedWindow(hwnd uintptr) bool {
	isVisible, _, _ := isWindowVisible.Call(hwnd)
	if isVisible == 0 {
		return false
	}

	isIcon, _, _ := isIconic.Call(hwnd)
	if isIcon != 0 {
		return false
	}

	return isAppWindow(hwnd)
}

func isAppWindow(hwnd uintptr) bool {
	root, _, _ := getAncestor.Call(hwnd, 2) // GA_ROOT
	if root != hwnd {
		return false
	}
	var cloaked int32
	ret, _, _ := dwmGetWindowAttribute.Call(hwnd, uintptr(14), uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	if ret != 0 {
		return false
	}

	if cloaked != 0 {
		return false
	}

	exStyle, _, _ := getWindowLongW.Call(hwnd, ^uintptr(19))
	if exStyle&0x00000080 != 0 {
		return false
	}

	owner, _, _ := getWindow.Call(hwnd, uintptr(4))
	if owner != 0 {
		return false
	}

	return true
}

func getWindowInfo(hwnd uintptr) (core.Window, error) {
	pid, err := getPid(hwnd)
	if err != nil {
		return core.Window{}, err
	}

	proc, _, err := openProcess.Call(access, 0, uintptr(pid))
	if proc == 0 {
		return core.Window{}, err
	}
	defer procCloseHandle.Call(proc)

	exeName, err := getExeName(proc)
	if err != nil {
		return core.Window{}, err
	}

	windowTitle := getWindowTitle(hwnd)

	window := core.Window{
		Handle: hwnd,
		Pid:    int(pid),
		Title:  windowTitle,
		Exe:    exeName,
	}

	return window, nil
}

func getPid(hwnd uintptr) (int32, error) {
	var pid int32 = 0
	ret, _, err := getWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if ret == 0 {
		return pid, err
	}
	return pid, nil
}

func getExeName(proc uintptr) (string, error) {
	eName := make([]uint16, 256)
	for {
		n := uint32(len(eName))
		ret, _, err := queryFullProcessImageName.Call(proc, 0, uintptr(unsafe.Pointer(&eName[0])), uintptr(unsafe.Pointer(&n)))
		if ret != 0 {
			eName = eName[:n]
			break
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER || len(eName) >= 32768 {
			return "", err
		}
		eName = make([]uint16, 2*len(eName))
	}

	name := windows.UTF16ToString(eName)
	i := strings.LastIndex(name, "\\")
	if i != -1 {
		name = name[i+1:]
	}

	if len(name) >= 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4]
	}
	return name, nil
}

func getWindowTitle(hwnd uintptr) string {
	length, _, _ := getWindowTextLength.Call(hwnd)
	wName := make([]uint16, int(min(length, 32767))+1)
	_, _, _ = getWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&wName[0])), uintptr(len(wName)))
	return windows.UTF16ToString(wName)
}

func getForegroundHandle() uintptr {
	fHwnd, _, _ := getForegroundWindow.Call()
	return fHwnd
}

func getClassName(hwnd uintptr) (string, error) {
	wName := make([]uint16, 256)
	ret, _, err := getClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&wName[0])), uintptr(len(wName)))
	if int32(ret) == 0 {
		return "", err
	}
	return windows.UTF16ToString(wName), nil

}
