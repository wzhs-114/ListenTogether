//go:build windows

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestNativeDesktopLyricsCompositesOnScreen(t *testing.T) {
	if os.Getenv("MUSICPARTY_DESKTOP_LYRICS_VISIBLE_TEST") != "1" {
		t.Skip("requires an interactive Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := lyricUser32.NewProc("GetDC").Call(0)
	if screen == 0 {
		t.Fatal("cannot capture the desktop")
	}
	defer lyricUser32.NewProc("ReleaseDC").Call(0, screen)
	bitBlt := lyricGDI.NewProc("BitBlt")
	getRect := lyricUser32.NewProc("GetWindowRect")
	flush := lyricGDI.NewProc("GdiFlush")

	w := &nativeLyrics{}
	defer w.Close()
	for _, frame := range []desktopLyricsFrame{
		{Visible: true, Text: "桌面歌词显示测试", Tint: 0x3e0099},
		{Visible: true, Text: "桌面歌词刷新测试", Tint: 0x047b25},
	} {
		presented := make(chan bool, 1)
		w.Update(frame, func(ok bool) { presented <- ok })
		select {
		case ok := <-presented:
			if !ok {
				t.Fatal("Windows rejected the lyric frame")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing native presentation result")
		}
		w.mu.Lock()
		hwnd := w.hwnd
		w.mu.Unlock()
		var rect lyricRect
		if ok, _, _ := getRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
			t.Fatal("cannot locate the lyric window")
		}
		capture := newLyricSurface(int(rect.right-rect.left), int(rect.bottom-rect.top), 96)
		if capture == nil {
			t.Fatal("cannot allocate screen capture")
		}
		defer capture.close()
		want := desktopLyricInk(frame.Tint).primary
		var matches int
		for until := time.Now().Add(2 * time.Second); time.Now().Before(until); time.Sleep(30 * time.Millisecond) {
			ok, _, _ := bitBlt.Call(capture.dc, 0, 0, uintptr(capture.width), uintptr(capture.height),
				screen, uintptr(rect.left), uintptr(rect.top), 0x40cc0020) // CAPTUREBLT | SRCCOPY
			if ok == 0 {
				t.Fatal("cannot read the composited lyric rectangle")
			}
			flush.Call()
			matches = 0
			for p := 0; p < len(capture.pixels); p += 4 {
				pixel := capture.pixels[p : p+3]
				if uint32(pixel[2])<<16|uint32(pixel[1])<<8|uint32(pixel[0]) == want {
					matches++
				}
			}
			if matches >= 80 {
				break
			}
		}
		if matches < 80 {
			t.Fatalf("Windows accepted %q but only %d lyric-colored pixels reached the desktop", frame.Text, matches)
		}
	}
}

func TestNativeDesktopLyricsVisibleAndClickThroughOffscreen(t *testing.T) {
	w := &nativeLyrics{offscreen: true}
	t.Cleanup(w.Close)
	getStyle := lyricUser32.NewProc("GetWindowLongPtrW")
	visible := lyricUser32.NewProc("IsWindowVisible")
	send := lyricUser32.NewProc("SendMessageW")
	getRect := lyricUser32.NewProc("GetWindowRect")
	handle := func() uintptr {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.hwnd
	}
	wait := func(predicate func(uintptr) bool) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			if hwnd := handle(); hwnd != 0 && predicate(hwnd) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("native lyric window did not reach the expected state")
	}
	presented := make(chan bool, 1)
	w.Update(desktopLyricsFrame{Visible: true, Text: "银河在窗外流过"}, func(ok bool) { presented <- ok })
	var initial lyricRect
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		style, _, _ := getStyle.Call(h, ^uintptr(19))
		hit, _, _ := send.Call(h, 0x0084, 0, 0)
		getRect.Call(h, uintptr(unsafe.Pointer(&initial)))
		return shown != 0 && style&lyricWindowStyle == lyricWindowStyle && style&lyricTransparent == 0 && hit == 2
	})
	select {
	case ok := <-presented:
		if !ok {
			t.Fatal("native presentation did not succeed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing native presentation result")
	}
	w.Update(desktopLyricsFrame{Visible: true, Locked: true, Text: "下一行", Translation: "The next line"}, nil)
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		style, _, _ := getStyle.Call(h, ^uintptr(19))
		hit, _, _ := send.Call(h, 0x0084, 0, 0)
		var got lyricRect
		getRect.Call(h, uintptr(unsafe.Pointer(&got)))
		return shown != 0 && style&lyricTransparent != 0 && hit == ^uintptr(0) && got == initial
	})
	w.Update(desktopLyricsFrame{}, nil)
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		return shown == 0
	})
	w.Update(desktopLyricsFrame{Visible: true, Tint: 0xe97668, Text: "再见，昨天"}, nil)
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		style, _, _ := getStyle.Call(h, ^uintptr(19))
		return shown != 0 && style&lyricTransparent == 0
	})
}

func TestNativeDesktopLyricsRendersOnlyOutlinedGlyphs(t *testing.T) {
	frames := []desktopLyricsFrame{
		{Visible: true, Tint: 0x5b8bdb, Text: "银河在窗外流过", Translation: "The stars slip past the window."},
		{Visible: true, Tint: 0xe97668, Text: "愿所有的遗憾，都在晚风里释怀", Translation: "Let the evening breeze carry our regrets away."},
		{Visible: true, Text: "再见，昨天"},
	}
	backdrops := [][2]uint32{{0xf8faff, 0xcfdcea}, {0x141523, 0x3a2635}, {0xe7ebf5, 0x333e56}}
	sheet := image.NewRGBA(image.Rect(0, 0, 620, 3*100))
	for i, frame := range frames {
		got := renderNativeLyric(t, frame, 820, 94, 96)
		ink := desktopLyricInk(frame.Tint)
		var primary, secondary, edges int
		for p := 0; p < len(got.Pix); p += 4 {
			if got.Pix[p+3] == 0 {
				continue
			}
			if a := got.Pix[p+3]; a < 255 {
				if got.Pix[p] > a || got.Pix[p+1] > a || got.Pix[p+2] > a {
					t.Fatalf("caption %d: non-premultiplied pixel %v", i, got.Pix[p:p+4])
				}
				edges++
			} else {
				switch uint32(got.Pix[p])<<16 | uint32(got.Pix[p+1])<<8 | uint32(got.Pix[p+2]) {
				case ink.primary:
					primary++
				case ink.secondary:
					secondary++
				}
			}
		}
		if primary < 80 || (frame.Translation != "" && secondary < 40) || edges < 100 {
			t.Fatalf("caption %d: primary=%d secondary=%d edges=%d", i, primary, secondary, edges)
		}
		y := i * 100
		for x := 0; x < sheet.Bounds().Dx(); x++ {
			rgb := mixLyricRGB(backdrops[i][0], backdrops[i][1], uint32(x*100/sheet.Bounds().Dx()))
			paint := color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
			draw.Draw(sheet, image.Rect(x, y, x+1, y+100), image.NewUniform(paint), image.Point{}, draw.Src)
		}
		draw.Draw(sheet, image.Rect(0, y, 620, y+87), got, image.Pt(100, 7), draw.Over)
	}
	if path := os.Getenv("MUSICPARTY_DESKTOP_LYRICS_PNG"); path != "" {
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, sheet); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeDesktopLyricsLeavesDesktopVisibleBetweenWords(t *testing.T) {
	for _, dpi := range []int{96, 144, 192} {
		w, h := 820*dpi/96, 94*dpi/96
		got := renderNativeLyric(t, desktopLyricsFrame{Visible: true, Text: "随风　　而去"}, w, h, dpi)
		for y := 0; y < h; y++ {
			if got.RGBAAt(w/2, y).A != 0 {
				t.Fatalf("at DPI %d, found a backdrop between glyphs at row %d", dpi, y)
			}
		}
	}
}

func TestNativeDesktopLyricsFitsLongLines(t *testing.T) {
	got := renderNativeLyric(t, desktopLyricsFrame{Visible: true,
		Text: strings.Repeat("没有独自消失的星光", 12), Translation: strings.Repeat("Never alone in the starlight. ", 15)}, 500, 94, 96)
	var left, right, rows int
	for y := 0; y < 94; y++ {
		var painted bool
		for x := 0; x < 500; x++ {
			if got.RGBAAt(x, y).A != 0 {
				if x < 12 || x >= 488 {
					t.Fatalf("text escaped its margins at x=%d", x)
				}
				if x < 50 {
					left++
				}
				if x >= 450 {
					right++
				}
				painted = true
			}
		}
		if painted {
			rows++
		}
	}
	if left == 0 || right == 0 || rows < 25 {
		t.Fatalf("long caption was missing or clipped: left=%d right=%d rows=%d", left, right, rows)
	}
}

func renderNativeLyric(t *testing.T, frame desktopLyricsFrame, width, height, dpi int) *image.RGBA {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	surface := newLyricSurface(width, height, dpi)
	if surface == nil {
		t.Fatal("cannot allocate drawing surface")
	}
	defer surface.close()
	surface.draw(frame)
	raw := surface.pixels // BGRA, top-down and premultiplied
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(raw); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = raw[i+2], raw[i+1], raw[i], raw[i+3]
	}
	return out
}
