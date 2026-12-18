package main

import (
	"context"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// Each process owns one Wails window. The adapter and all callbacks run on
// its UI thread. No controller reference crosses into JS or a worker thread.
type viewAdapter interface {
	WithListenTogetherView(func(uintptr, *edge.Chromium))
}

func watchWebViewMemory(ctx context.Context) {
	if adapter, ok := ctx.Value("frontend").(viewAdapter); ok {
		adapter.WithListenTogetherView(installMemoryPolicy)
	}
}

var (
	viewUser           = windows.NewLazySystemDLL("user32.dll")
	viewControls       = windows.NewLazySystemDLL("comctl32.dll")
	viewSubclass       = viewControls.NewProc("SetWindowSubclass")
	viewRemoveSubclass = viewControls.NewProc("RemoveWindowSubclass")
	viewDefault        = viewControls.NewProc("DefSubclassProc")
	viewForeground     = viewUser.NewProc("GetForegroundWindow")
	viewIconic         = viewUser.NewProc("IsIconic")
	viewSetTimer       = viewUser.NewProc("SetTimer")
	viewKillTimer      = viewUser.NewProc("KillTimer")
	viewCallback       uintptr
	ownedView          *memoryPolicy
	view19ID, _        = windows.GUIDFromString("{6921F954-79B0-437F-A997-C85811897C68}")
)

// WebView2.h, ICoreWebView2_19 inherits ICoreWebView2_18. The generated
// go-webview2 v1.0.22 _19 wrapper omits the inherited methods. Use the full
// COM layout (119 get, 120 put), and release both references on the UI thread.
type view19 struct{ methods *[121]uintptr }

func memoryLevel(view *edge.Chromium, level uint32) bool {
	controller := view.GetController()
	if controller == nil {
		return false
	}
	core, err := controller.GetCoreWebView2()
	if err != nil || core == nil {
		return false
	}
	defer core.Release()
	var target *view19
	unknown := *(**[3]uintptr)(unsafe.Pointer(core))
	hr, _, _ := syscall.SyscallN(unknown[0], uintptr(unsafe.Pointer(core)), uintptr(unsafe.Pointer(&view19ID)), uintptr(unsafe.Pointer(&target)))
	if int32(hr) < 0 || target == nil {
		return false
	}
	defer syscall.SyscallN(target.methods[2], uintptr(unsafe.Pointer(target)))
	hr, _, _ = syscall.SyscallN(target.methods[120], uintptr(unsafe.Pointer(target)), uintptr(level))
	return int32(hr) >= 0
}

const (
	idleTimer   = 0x4c544d
	idleDelayMS = 5000
)

type memoryPolicy struct {
	hwnd                 uintptr
	view                 *edge.Chromium
	hidden, low, pending bool
}

func installMemoryPolicy(hwnd uintptr, view *edge.Chromium) {
	if ownedView != nil || hwnd == 0 || view == nil {
		return
	}
	if viewCallback == 0 {
		viewCallback = syscall.NewCallback(memoryMessage)
	}
	ok, _, _ := viewSubclass.Call(hwnd, viewCallback, idleTimer, 0)
	if ok == 0 {
		return
	}
	ownedView = &memoryPolicy{hwnd: hwnd, view: view}
	ownedView.syncState()
}

func (p *memoryPolicy) cancelTimer() {
	if p.pending {
		viewKillTimer.Call(p.hwnd, idleTimer)
		p.pending = false
	}
}

// Minimized windows can drop their compositor surfaces. A visible window
// behind another app must keep painting. Both retain audio, JS and sockets.
func (p *memoryPolicy) syncState() {
	iconic, _, _ := viewIconic.Call(p.hwnd)
	foreground, _, _ := viewForeground.Call()
	p.apply(iconic != 0, foreground == p.hwnd)
}

func (p *memoryPolicy) apply(minimized, active bool) {
	if minimized && !p.hidden {
		if p.view.Hide() == nil {
			p.hidden = true
		}
	}
	if !minimized && (active || p.hidden) {
		p.cancelTimer()
		if p.low && memoryLevel(p.view, 0) {
			p.low = false
		}
		if p.hidden && p.view.Show() == nil {
			p.hidden = false
		}
	}
	if (minimized || !active) && !p.low && !p.pending {
		timer, _, _ := viewSetTimer.Call(p.hwnd, idleTimer, idleDelayMS, 0)
		p.pending = timer != 0
	}
}

func memoryMessage(hwnd uintptr, msg uint32, wp, lp, id, data uintptr) uintptr {
	const (
		wmActivate  = 0x0006
		wmTimer     = 0x0113
		wmNcDestroy = 0x0082
	)
	p := ownedView
	if p != nil && p.hwnd == hwnd {
		switch msg {
		case wmTimer:
			if wp == idleTimer {
				if p.pending {
					p.cancelTimer()
					foreground, _, _ := viewForeground.Call()
					if p.hidden || foreground != hwnd {
						p.low = memoryLevel(p.view, 1)
					}
				}
				return 0
			}
		case wmNcDestroy:
			p.cancelTimer()
			viewRemoveSubclass.Call(hwnd, viewCallback, id)
			ownedView = nil
		}
	}
	result, _, _ := viewDefault.Call(hwnd, uintptr(msg), wp, lp)
	if p != nil && p == ownedView && hwnd == p.hwnd {
		switch msg {
		case wmSize:
			p.syncState()
		case wmActivate:
			iconic, _, _ := viewIconic.Call(hwnd)
			p.apply(iconic != 0, wp&0xffff != 0)
		}
	}
	return result
}
