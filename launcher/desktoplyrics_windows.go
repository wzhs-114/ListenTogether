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
)

var (
	lyricUser32    = windows.NewLazySystemDLL("user32.dll")
	lyricGDI       = windows.NewLazySystemDLL("gdi32.dll")
	lyricRegister  = lyricUser32.NewProc("RegisterClassExW")
	lyricUnreg     = lyricUser32.NewProc("UnregisterClassW")
	lyricCreate    = lyricUser32.NewProc("CreateWindowExW")
	lyricDestroy   = lyricUser32.NewProc("DestroyWindow")
	lyricDefault   = lyricUser32.NewProc("DefWindowProcW")
	lyricMessage   = lyricUser32.NewProc("GetMessageW")
	lyricTranslate = lyricUser32.NewProc("TranslateMessage")
	lyricDispatch  = lyricUser32.NewProc("DispatchMessageW")
	lyricPost      = lyricUser32.NewProc("PostMessageW")
	lyricQuit      = lyricUser32.NewProc("PostQuitMessage")
	lyricPosition  = lyricUser32.NewProc("SetWindowPos")
	lyricVisible   = lyricUser32.NewProc("IsWindowVisible")
	lyricStyle     = lyricUser32.NewProc("SetWindowLongPtrW")
	lyricLayer     = lyricUser32.NewProc("UpdateLayeredWindow")
	lyricSPI       = lyricUser32.NewProc("SystemParametersInfoW")
	lyricDPI       = lyricUser32.NewProc("GetDpiForSystem")
	lyricText      = lyricUser32.NewProc("DrawTextW")
	lyricCursor    = lyricUser32.NewProc("LoadCursorW")
	lyricMemoryDC  = lyricGDI.NewProc("CreateCompatibleDC")
	lyricDeleteDC  = lyricGDI.NewProc("DeleteDC")
	lyricDIB       = lyricGDI.NewProc("CreateDIBSection")
	lyricFlushGDI  = lyricGDI.NewProc("GdiFlush")
	lyricFont      = lyricGDI.NewProc("CreateFontW")
	lyricDelete    = lyricGDI.NewProc("DeleteObject")
	lyricSelect    = lyricGDI.NewProc("SelectObject")
	lyricTextColor = lyricGDI.NewProc("SetTextColor")
	lyricBkMode    = lyricGDI.NewProc("SetBkMode")
)

type lyricRect struct{ left, top, right, bottom int32 }
type lyricPoint struct{ x, y int32 }

type nativeLyrics struct {
	mu                         sync.Mutex
	hwnd                       uintptr
	frame                      desktopLyricsFrame
	presented                  func(bool)
	scheduled, started, closed bool
	done                       chan struct{}
	offscreen                  bool // opt-in native smoke test, never activates or appears on the desktop
	// Only on the window's message thread:
	display desktopLyricsFrame
	surface *lyricSurface
}

func newDesktopLyricsOverlay() desktopLyricsOverlay { return &nativeLyrics{} }

func (w *nativeLyrics) Update(frame desktopLyricsFrame, presented func(bool)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		if presented != nil {
			presented(false)
		}
		return
	}
	w.frame, w.presented = frame, presented
	if !w.started {
		if frame.Visible {
			w.started, w.done = true, make(chan struct{})
			go w.run(w.done)
		} else {
			w.presented = nil
			if presented != nil {
				presented(true)
			}
		}
	} else if w.hwnd != 0 && !w.scheduled {
		posted, _, _ := lyricPost.Call(w.hwnd, lyricMessageUpdate, 0, 0)
		w.scheduled = posted != 0
		if !w.scheduled {
			w.presented = nil
			if presented != nil {
				presented(false)
			}
		}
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
		presented := w.presented
		w.presented = nil
		w.started, w.hwnd, w.scheduled = false, 0, false
		w.mu.Unlock()
		if presented != nil {
			presented(false)
		}
	}()
	w.display = desktopLyricsFrame{}
	dpi, _, _ := lyricDPI.Call()
	if dpi == 0 {
		dpi = 96
	}
	px := func(size int) int { return size * int(dpi) / 96 }
	work := lyricRect{right: 1280, bottom: 720}
	lyricSPI.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0) // SPI_GETWORKAREA
	width, height := min(px(820), int(work.right-work.left)-px(28)), px(94)
	w.surface = newLyricSurface(width, height, int(dpi))
	if w.surface == nil {
		return
	}
	defer w.surface.close()
	title, _ := windows.UTF16PtrFromString("ListenTogether · 桌面歌词")
	class, _ := windows.UTF16PtrFromString("ListenTogetherDesktopLyrics")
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

	x, y := int(work.left)+(int(work.right-work.left)-width)/2, int(work.bottom)-height-px(30)
	if w.offscreen {
		x, y = 30000, 30000
	}
	hwnd, _, _ := lyricCreate.Call(lyricWindowStyle, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		0x80000000, uintptr(x), uintptr(y),
		uintptr(width), uintptr(height), 0, 0, uintptr(module), 0) // WS_POPUP
	if hwnd == 0 {
		return
	}
	defer lyricDestroy.Call(hwnd)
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

func (w *nativeLyrics) applyFrame(hwnd uintptr) {
	w.mu.Lock()
	next, closed, presented := w.frame, w.closed, w.presented
	w.scheduled, w.presented = false, nil
	w.mu.Unlock()
	ok := false
	if presented != nil {
		defer func() { presented(ok) }()
	}
	if closed {
		lyricQuit.Call(0)
		return
	}
	old := w.display
	if next.Visible && (!old.Visible || old.Text != next.Text || old.Translation != next.Translation || old.Tint != next.Tint) {
		w.surface.draw(next)
		if !w.surface.present(hwnd) {
			return
		}
	}
	visible, _, _ := lyricVisible.Call(hwnd)
	if next.Visible != (visible != 0) {
		var changed uintptr
		if next.Visible {
			changed, _, _ = lyricPosition.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x53) // TOPMOST, SHOWWINDOW, NOACTIVATE/NOMOVE/NOSIZE
		} else {
			changed, _, _ = lyricPosition.Call(hwnd, 0, 0, 0, 0, 0, 0x97) // HIDEWINDOW, keep position and z-order, no activation
		}
		if changed == 0 {
			return
		}
	}
	if old.Locked != next.Locked {
		style := uintptr(lyricWindowStyle)
		if next.Locked {
			style |= lyricTransparent
		}
		lyricStyle.Call(hwnd, ^uintptr(19), style) // GWL_EXSTYLE (-20)
	}
	w.display = next
	ok = true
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
		return 2 // HTCAPTION: drag by the text. Zero-alpha areas pass clicks through.
	}
	result, _, _ := lyricDefault.Call(hwnd, message, wParam, lParam)
	return result
}

func newLyricFont(size int, weight uintptr) uintptr {
	name, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	font, _, _ := lyricFont.Call(uintptr(-int64(size)), 0, 0, 0, weight, 0, 0, 0,
		1, 0, 0, 4, 0, uintptr(unsafe.Pointer(name))) // DEFAULT_CHARSET, ANTIALIASED_QUALITY
	return font
}

type lyricBitmapHeader struct {
	size                   uint32
	width, height          int32
	planes, bits           uint16
	compression, imageSize uint32
	xPels, yPels           int32
	used, important        uint32
}

type lyricStroke struct{ dx, dy, weight int }

type lyricSurface struct {
	dc, bitmap, oldBitmap, primaryFont, secondaryFont uintptr
	width, height, scale                              int
	pixels, coverage                                  []byte // BGRA backing store; one grayscale mask
	stroke                                            []lyricStroke
}

func newLyricSurface(width, height, scale int) *lyricSurface {
	dc, _, _ := lyricMemoryDC.Call(0)
	if dc == 0 {
		return nil
	}
	header := lyricBitmapHeader{size: 40, width: int32(width), height: -int32(height), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bitmap, _, _ := lyricDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		lyricDeleteDC.Call(dc)
		return nil
	}
	oldBitmap, _, _ := lyricSelect.Call(dc, bitmap)
	s := &lyricSurface{
		dc: dc, bitmap: bitmap, oldBitmap: oldBitmap, width: width, height: height, scale: scale,
		pixels: unsafe.Slice((*byte)(bits), width*height*4), coverage: make([]byte, width*height),
	}
	s.primaryFont, s.secondaryFont = newLyricFont(s.px(28), 600), newLyricFont(s.px(16), 400)
	lyricBkMode.Call(dc, 1) // TRANSPARENT
	lyricTextColor.Call(dc, 0xffffff)
	radius := max(1, s.px(2))
	radiusSquared := radius * radius
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if distanceSquared := dx*dx + dy*dy; distanceSquared <= radiusSquared {
				weight := 255 - 212*distanceSquared*distanceSquared/(radiusSquared*radiusSquared)
				s.stroke = append(s.stroke, lyricStroke{dx, dy, weight})
			}
		}
	}
	return s
}

func (s *lyricSurface) px(size int) int { return size * s.scale / 96 }

func (s *lyricSurface) close() {
	lyricSelect.Call(s.dc, s.oldBitmap)
	lyricDelete.Call(s.bitmap)
	lyricDelete.Call(s.primaryFont)
	lyricDelete.Call(s.secondaryFont)
	lyricDeleteDC.Call(s.dc)
}

func (s *lyricSurface) draw(frame desktopLyricsFrame) {
	clear(s.pixels)
	bottom := s.height - s.px(5)
	row := lyricRect{left: int32(s.px(14)), right: int32(s.width - s.px(14)),
		top: int32(bottom - s.px(47)), bottom: int32(bottom)}
	translationTop := s.height
	if frame.Translation != "" {
		translationTop = bottom - s.px(27)
		row.top, row.bottom = int32(translationTop-s.px(37)), int32(translationTop)
	}
	drawLyricLine(s.dc, &row, frame.Text, s.primaryFont)
	if frame.Translation != "" {
		row.top, row.bottom = int32(translationTop), int32(bottom-s.px(8))
		drawLyricLine(s.dc, &row, frame.Translation, s.secondaryFont)
	}
	lyricFlushGDI.Call() // synchronize GDI before reading its grayscale glyph mask

	// Expand just the edges of each glyph for the outline. Unpainted desktop
	// and the spaces between words remain transparent, not a draggable panel.
	for p := range s.coverage {
		s.coverage[p], s.pixels[4*p+3] = s.pixels[4*p], 0
	}
	for p, a := range s.coverage {
		if a == 0 {
			continue
		}
		x, y := p%s.width, p/s.width
		for _, sample := range s.stroke {
			tx, ty := x+sample.dx, y+sample.dy
			if tx >= 0 && tx < s.width && ty >= 0 && ty < s.height {
				alpha := (ty*s.width+tx)*4 + 3
				s.pixels[alpha] = max(s.pixels[alpha], byte(int(a)*sample.weight/255))
			}
		}
	}

	// Draw tinted fill over the outline, with premultiplied alpha for Win32.
	ink := desktopLyricInk(frame.Tint)
	foreground := ink.primary
	translationStart := translationTop * s.width
	for p, a := range s.coverage {
		if p == translationStart {
			foreground = ink.secondary
		}
		pixel := s.pixels[4*p : 4*p+4]
		if pixel[3] == 0 {
			continue
		}
		fillAlpha := uint32(a)
		outlineAlpha := uint32(pixel[3]) * (255 - fillAlpha) / 255
		for channel := 0; channel < 3; channel++ {
			fill := (foreground >> (8 * channel)) & 255
			outline := (ink.outline >> (8 * channel)) & 255
			pixel[channel] = byte((fill*fillAlpha + outline*outlineAlpha + 127) / 255)
		}
		pixel[3] = byte(fillAlpha + outlineAlpha)
	}
}

func (s *lyricSurface) present(hwnd uintptr) bool {
	source := lyricPoint{}
	size := lyricPoint{x: int32(s.width), y: int32(s.height)}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, full opacity, AC_SRC_ALPHA
	// Passing no size can return success without submitting any pixels.
	result, _, _ := lyricLayer.Call(hwnd, 0, 0, uintptr(unsafe.Pointer(&size)), s.dc, uintptr(unsafe.Pointer(&source)), 0,
		uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA; keep the user's dragged position
	return result != 0
}

func drawLyricLine(dc uintptr, rect *lyricRect, text string, font uintptr) {
	if text == "" {
		return
	}
	line, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	old, _, _ := lyricSelect.Call(dc, font)
	defer lyricSelect.Call(dc, old)
	lyricText.Call(dc, uintptr(unsafe.Pointer(line)), ^uintptr(0), uintptr(unsafe.Pointer(rect)),
		0x8825) // DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX | DT_END_ELLIPSIS
}
