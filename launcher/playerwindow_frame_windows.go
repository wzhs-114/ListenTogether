package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

const (
	whCallWndProcRet = 12
	wmSize           = 0x0005
	sizeMinimized    = 1
	sizeMaximized    = 2

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
)

var (
	playerUser32          = syscall.NewLazyDLL("user32.dll")
	playerGetThreadID     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
	playerSetHook         = playerUser32.NewProc("SetWindowsHookExW")
	playerUnhook          = playerUser32.NewProc("UnhookWindowsHookEx")
	playerCallNextHook    = playerUser32.NewProc("CallNextHookEx")
	playerGetClassName    = playerUser32.NewProc("GetClassNameW")
	playerSetWindowPos    = playerUser32.NewProc("SetWindowPos")
	playerRestoreCallback = syscall.NewCallback(onPlayerWindowMessage)

	// Accessed only by the playback window's locked UI thread.
	minimizedPlayerWindow uintptr
)

type playerWindowMessage struct {
	result, lParam, wParam uintptr
	message                uint32
	window                 uintptr
}

// Wails can carry the normal window's one-pixel WebView inset into a restored
// maximized window. Watch WM_SIZE after Wails handles it, so the frame can be
// recalculated once Wails has cleared its internal minimizing flag.
func watchPlayerWindowRestore() func() {
	runtime.LockOSThread()
	threadID, _, _ := playerGetThreadID.Call()
	hook, _, _ := playerSetHook.Call(whCallWndProcRet, playerRestoreCallback, 0, threadID)
	return func() {
		if hook != 0 {
			playerUnhook.Call(hook)
		}
		minimizedPlayerWindow = 0
		runtime.UnlockOSThread()
	}
}

func onPlayerWindowMessage(code int32, wParam uintptr, data *playerWindowMessage) uintptr {
	result, _, _ := playerCallNextHook.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(data)))
	if code != 0 || data == nil || data.message != wmSize || data.window == 0 {
		return result
	}

	hwnd := data.window
	if data.wParam == sizeMinimized {
		var className [64]uint16
		playerGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&className[0])), uintptr(len(className)))
		if syscall.UTF16ToString(className[:]) == "wailsWindow" {
			minimizedPlayerWindow = hwnd
		}
		return result
	}
	if hwnd != minimizedPlayerWindow {
		return result
	}
	minimizedPlayerWindow = 0 // Clear before SetWindowPos sends nested messages.
	if data.wParam == sizeMaximized {
		playerSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
			swpFrameChanged|swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate)
	}
	return result
}
