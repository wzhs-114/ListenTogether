//go:build windows

package main

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"
	"unsafe"
)

func TestNativeDesktopLyricsVisibleAndClickThroughOffscreen(t *testing.T) {
	w := &nativeLyrics{offscreen: true}
	t.Cleanup(w.Close)
	getStyle := lyricUser32.NewProc("GetWindowLongPtrW")
	visible := lyricUser32.NewProc("IsWindowVisible")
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
	w.Update(desktopLyricsFrame{Visible: true, Text: "银河在窗外流过"})
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		style, _, _ := getStyle.Call(h, ^uintptr(19))
		return shown != 0 && style&lyricWindowStyle == lyricWindowStyle && style&lyricTransparent == 0
	})
	w.Update(desktopLyricsFrame{Visible: true, Locked: true, Text: "下一行", Translation: "The next line"})
	wait(func(h uintptr) bool {
		style, _, _ := getStyle.Call(h, ^uintptr(19))
		return style&lyricTransparent != 0
	})
	w.Update(desktopLyricsFrame{})
	wait(func(h uintptr) bool {
		shown, _, _ := visible.Call(h)
		return shown == 0
	})
}

func TestNativeDesktopLyricsRendersTextAndTransparentCorners(t *testing.T) {
	const width, height = 820, 94
	type bitmapHeader struct {
		size                   uint32
		width, height          int32
		planes, bits           uint16
		compression, imageSize uint32
		xPels, yPels           int32
		used, important        uint32
	}
	header := bitmapHeader{size: 40, width: width, height: -height, planes: 1, bits: 32}
	dc, _, _ := lyricGDI.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("cannot allocate drawing surface")
	}
	defer lyricGDI.NewProc("DeleteDC").Call(dc)
	var pixels unsafe.Pointer
	bitmap, _, _ := lyricGDI.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0,
		uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 || pixels == nil {
		t.Fatal("cannot create desktop lyrics bitmap")
	}
	defer lyricDelete.Call(bitmap)
	old, _, _ := lyricSelect.Call(dc, bitmap)
	defer lyricSelect.Call(dc, old)
	w := nativeLyrics{width: width, height: height, scale: 96}
	w.keyBrush, _, _ = lyricBrush.Call(lyricChroma)
	w.paperBrush, _, _ = lyricBrush.Call(0x00201916)
	w.primaryFont, w.secondFont = newLyricFont(29, 650), newLyricFont(18, 500)
	for _, object := range []uintptr{w.keyBrush, w.paperBrush, w.primaryFont, w.secondFont} {
		defer lyricDelete.Call(object)
	}
	w.display = desktopLyricsFrame{Visible: true, Text: "银河在窗外流过", Translation: "The stars slip past the window."}
	w.draw(dc)
	lyricGDI.NewProc("GdiFlush").Call()
	raw := unsafe.Slice((*byte)(pixels), width*height*4) // BGRA, top-down
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	var lightPixels, translationPixels int
	for i := 0; i < len(raw); i += 4 {
		r, g, b := raw[i+2], raw[i+1], raw[i]
		alpha := byte(255)
		if r == 255 && g == 0 && b == 255 {
			r, g, b, alpha = 0, 0, 0, 0
		}
		if alpha != 0 && r > 235 && g > 235 && b > 235 {
			lightPixels++
		}
		if alpha != 0 && r > 230 && g > 200 && b > 170 && b < 220 {
			translationPixels++
		}
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = r, g, b, alpha
	}
	if out.Pix[3] != 0 || lightPixels < 80 || translationPixels < 80 {
		t.Fatalf("missing transparent corners or rendered bilingual text: original pixels=%d, translation=%d", lightPixels, translationPixels)
	}
	if path := os.Getenv("MUSICPARTY_DESKTOP_LYRICS_PNG"); path != "" {
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, out); err != nil {
			t.Fatal(err)
		}
	}
}
