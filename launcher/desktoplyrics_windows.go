//go:build windows

package main

import (
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	lyricMessageUpdate = 0x8000 + 47
	lyricWindowStyle   = 0x08080088 // NOACTIVATE | LAYERED | TOOLWINDOW | TOPMOST
	lyricTransparent   = 0x20
	lyricChroma        = 0x00ff00ff
)

var (
	lyricUser32     = windows.NewLazySystemDLL("user32.dll")
	lyricGDI        = windows.NewLazySystemDLL("gdi32.dll")
	lyricRegister   = lyricUser32.NewProc("RegisterClassExW")
	lyricUnreg      = lyricUser32.NewProc("UnregisterClassW")
	lyricCreate     = lyricUser32.NewProc("CreateWindowExW")
	lyricDestroy    = lyricUser32.NewProc("DestroyWindow")
	lyricDefault    = lyricUser32.NewProc("DefWindowProcW")
	lyricMessage    = lyricUser32.NewProc("GetMessageW")
	lyricTranslate  = lyricUser32.NewProc("TranslateMessage")
	lyricDispatch   = lyricUser32.NewProc("DispatchMessageW")
	lyricPost       = lyricUser32.NewProc("PostMessageW")
	lyricQuit       = lyricUser32.NewProc("PostQuitMessage")
	lyricPosition   = lyricUser32.NewProc("SetWindowPos")
	lyricStyle      = lyricUser32.NewProc("SetWindowLongPtrW")
	lyricLayer      = lyricUser32.NewProc("SetLayeredWindowAttributes")
	lyricSPI        = lyricUser32.NewProc("SystemParametersInfoW")
	lyricDPI        = lyricUser32.NewProc("GetDpiForSystem")
	lyricBegin      = lyricUser32.NewProc("BeginPaint")
	lyricEnd        = lyricUser32.NewProc("EndPaint")
	lyricInvalidate = lyricUser32.NewProc("InvalidateRect")
	lyricFill       = lyricUser32.NewProc("FillRect")
	lyricText       = lyricUser32.NewProc("DrawTextW")
	lyricCursor     = lyricUser32.NewProc("LoadCursorW")
	lyricBrush      = lyricGDI.NewProc("CreateSolidBrush")
	lyricFont       = lyricGDI.NewProc("CreateFontW")
	lyricDelete     = lyricGDI.NewProc("DeleteObject")
	lyricSelect     = lyricGDI.NewProc("SelectObject")
	lyricRound      = lyricGDI.NewProc("RoundRect")
	lyricStock      = lyricGDI.NewProc("GetStockObject")
	lyricTextColor  = lyricGDI.NewProc("SetTextColor")
	lyricBkMode     = lyricGDI.NewProc("SetBkMode")
)

type lyricRect struct{ left, top, right, bottom int32 }

type lyricPaint struct {
	dc              uintptr
	erase           int32
	rect            lyricRect
	restore, update int32
	reserved        [32]byte
}

type nativeLyrics struct {
	mu                         sync.Mutex
	hwnd                       uintptr
	frame                      desktopLyricsFrame
	scheduled, started, closed bool
	done                       chan struct{}
	offscreen                  bool // opt-in native smoke test, never activates or appears on the desktop
	// Only on the window's message thread:
	display                           desktopLyricsFrame
	width, height, scale              int32
	keyBrush, primaryFont, secondFont uintptr
}

func newDesktopLyricsOverlay() desktopLyricsOverlay { return &nativeLyrics{} }

func (w *nativeLyrics) Update(frame desktopLyricsFrame) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.frame == frame {
		return
	}
	w.frame = frame
	if !w.started {
		if frame.Visible {
			w.started, w.done = true, make(chan struct{})
			go w.run(w.done)
		}
	} else if w.hwnd != 0 && !w.scheduled {
		w.scheduled = true
		lyricPost.Call(w.hwnd, lyricMessageUpdate, 0, 0)
	}
}

func (w *nativeLyrics) Close() {
	w.mu.Lock()
	w.closed = true
	if w.hwnd != 0 {
		lyricPost.Call(w.hwnd, 0x0010, 0, 0) // WM_CLOSE
	}
	done := w.done
	w.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
}

func (w *nativeLyrics) run(done chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(done)
	defer func() {
		w.mu.Lock()
		w.started, w.hwnd, w.scheduled = false, 0, false
		w.mu.Unlock()
	}()
	dpi, _, _ := lyricDPI.Call()
	if dpi == 0 {
		dpi = 96
	}
	w.scale = int32(dpi)
	work := lyricRect{right: 1280, bottom: 720}
	lyricSPI.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0) // SPI_GETWORKAREA
	w.width = min(w.px(820), work.right-work.left-w.px(28))
	w.height = w.px(94)
	title, _ := windows.UTF16PtrFromString("MusicParty · 桌面歌词")
	class, _ := windows.UTF16PtrFromString("MusicPartyDesktopLyrics")
	var module windows.Handle
	if windows.GetModuleHandleEx(2, nil, &module) != nil {
		return
	}
	cursor, _, _ := lyricCursor.Call(0, 32646) // IDC_SIZEALL
	wc := biliWindowClass{size: uint32(unsafe.Sizeof(biliWindowClass{})), className: class,
		proc: windows.NewCallback(w.windowProc), instance: uintptr(module), cursor: cursor}
	if registered, _, _ := lyricRegister.Call(uintptr(unsafe.Pointer(&wc))); registered == 0 {
		return
	}
	defer lyricUnreg.Call(uintptr(unsafe.Pointer(class)), uintptr(module))

	w.keyBrush, _, _ = lyricBrush.Call(lyricChroma)
	w.primaryFont = newLyricFont(w.px(28), 600)
	w.secondFont = newLyricFont(w.px(16), 400)
	defer func() {
		for _, object := range []uintptr{w.keyBrush, w.primaryFont, w.secondFont} {
			if object != 0 {
				lyricDelete.Call(object)
			}
		}
	}()
	x, y := work.left+(work.right-work.left-w.width)/2, work.bottom-w.height-w.px(30)
	if w.offscreen {
		x, y = 30000, 30000
	}
	hwnd, _, _ := lyricCreate.Call(lyricWindowStyle, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		0x80000000, uintptr(x), uintptr(y),
		uintptr(w.width), uintptr(w.height), 0, 0, uintptr(module), 0) // WS_POPUP
	if hwnd == 0 {
		return
	}
	defer lyricDestroy.Call(hwnd)
	if ok, _, _ := lyricLayer.Call(hwnd, lyricChroma, 0, 1); ok == 0 {
		return
	} // LWA_COLORKEY
	w.mu.Lock()
	w.hwnd = hwnd
	w.mu.Unlock()
	w.applyFrame(hwnd)
	for {
		var msg biliMessage
		got, _, _ := lyricMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(got) <= 0 {
			break
		}
		lyricTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		lyricDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (w *nativeLyrics) px(size int32) int32 { return size * w.scale / 96 }

func (w *nativeLyrics) applyFrame(hwnd uintptr) {
	w.mu.Lock()
	next, closed := w.frame, w.closed
	w.scheduled = false
	w.mu.Unlock()
	if closed {
		lyricQuit.Call(0)
		return
	}
	if next == w.display {
		return
	}
	old := w.display
	w.display = next
	if old.Locked != next.Locked {
		style := uintptr(lyricWindowStyle)
		if next.Locked {
			style |= lyricTransparent
		}
		lyricStyle.Call(hwnd, ^uintptr(19), style) // GWL_EXSTYLE (-20)
	}
	if next.Visible {
		if !old.Visible {
			lyricPosition.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x53) // TOPMOST, SHOWWINDOW, NOACTIVATE/NOMOVE/NOSIZE
		}
		lyricInvalidate.Call(hwnd, 0, 0)
	} else {
		lyricPosition.Call(hwnd, 0, 0, 0, 0, 0, 0x97) // HIDEWINDOW, keep position and z-order, no activation
	}
}

func (w *nativeLyrics) windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case lyricMessageUpdate:
		w.applyFrame(hwnd)
		return 0
	case 0x0010: // WM_CLOSE
		lyricQuit.Call(0)
		return 0
	case 0x0084: // WM_NCHITTEST
		if w.display.Locked {
			return ^uintptr(0)
		} // HTTRANSPARENT
		return 2 // HTCAPTION: drag the floating subtitle card.
	case 0x000F: // WM_PAINT
		w.paint(hwnd)
		return 0
	}
	result, _, _ := lyricDefault.Call(hwnd, message, wParam, lParam)
	return result
}

func newLyricFont(size int32, weight uintptr) uintptr {
	name, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	font, _, _ := lyricFont.Call(uintptr(-int64(size)), 0, 0, 0, weight, 0, 0, 0,
		1, 0, 0, 4, 0, uintptr(unsafe.Pointer(name))) // DEFAULT_CHARSET, ANTIALIASED_QUALITY
	return font
}

func (w *nativeLyrics) paint(hwnd uintptr) {
	var paint lyricPaint
	dc, _, _ := lyricBegin.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	defer lyricEnd.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	if dc == 0 {
		return
	}
	w.draw(dc)
}

func (w *nativeLyrics) draw(dc uintptr) {
	full := lyricRect{right: w.width, bottom: w.height}
	lyricFill.Call(dc, uintptr(unsafe.Pointer(&full)), w.keyBrush)
	if !w.display.Visible {
		return
	}

	// Fit the caption to the current text, but keep the native window itself
	// stationary. Transparent sides never swallow clicks.
	longest := max(measureLyricLine(dc, w.display.Text, w.primaryFont),
		measureLyricLine(dc, w.display.Translation, w.secondFont))
	width := min(w.width-w.px(4), max(w.px(152), longest+2*w.px(23)))
	left := (w.width - width) / 2
	bottom := w.height - w.px(5)
	height := w.px(47)
	if w.display.Translation != "" {
		height = w.px(70)
	}
	top := bottom - height
	board := lyricRect{left, top, left + width, bottom}
	ink := desktopLyricInk(w.display.Tint)
	nullPen, _, _ := lyricStock.Call(8)
	oldPen, _, _ := lyricSelect.Call(dc, nullPen)
	radius := w.px(25)
	drawLyricRound(dc, board, radius, ink.rim)
	inset := max(int32(1), w.px(1))
	drawLyricRound(dc, lyricRect{board.left + inset, board.top + inset, board.right - inset, board.bottom - inset},
		radius-2*inset, ink.paper)
	lyricSelect.Call(dc, oldPen)
	lyricBkMode.Call(dc, 1) // TRANSPARENT
	row := lyricRect{left: board.left + w.px(17), right: board.right - w.px(17), top: top, bottom: bottom}
	if w.display.Translation != "" {
		row.top, row.bottom = top+w.px(6), top+w.px(43)
	}
	drawLyricLine(dc, &row, w.display.Text, w.primaryFont, ink.primary)
	if w.display.Translation != "" {
		row.top, row.bottom = top+w.px(43), bottom-w.px(8)
		drawLyricLine(dc, &row, w.display.Translation, w.secondFont, ink.secondary)
	}
}

func lyricColorRef(rgb uint32) uintptr {
	return uintptr((rgb&255)<<16 | rgb&0xff00 | (rgb>>16)&255)
}

func drawLyricRound(dc uintptr, rect lyricRect, radius int32, color uint32) {
	brush, _, _ := lyricBrush.Call(lyricColorRef(color))
	if brush == 0 {
		return
	}
	old, _, _ := lyricSelect.Call(dc, brush)
	lyricRound.Call(dc, uintptr(rect.left), uintptr(rect.top), uintptr(rect.right), uintptr(rect.bottom),
		uintptr(radius), uintptr(radius))
	lyricSelect.Call(dc, old)
	lyricDelete.Call(brush)
}

func measureLyricLine(dc uintptr, text string, font uintptr) int32 {
	rect := lyricRect{}
	paintLyricText(dc, &rect, text, font, 0x0C20) // DT_CALCRECT | DT_SINGLELINE | DT_NOPREFIX
	return rect.right - rect.left
}

func drawLyricLine(dc uintptr, rect *lyricRect, text string, font uintptr, color uint32) {
	lyricTextColor.Call(dc, lyricColorRef(color))
	paintLyricText(dc, rect, text, font, 0x8825) // DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX | DT_END_ELLIPSIS
}

func paintLyricText(dc uintptr, rect *lyricRect, text string, font, flags uintptr) {
	if text == "" {
		return
	}
	line, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	old, _, _ := lyricSelect.Call(dc, font)
	defer lyricSelect.Call(dc, old)
	lyricText.Call(dc, uintptr(unsafe.Pointer(line)), ^uintptr(0), uintptr(unsafe.Pointer(rect)), flags)
}
