//go:build windows

package main

import (
	"image"
	"image/color"
	"image/draw"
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
	frames := []desktopLyricsFrame{
		{Visible: true, Tint: 0x5b8bdb, Text: "银河在窗外流过", Translation: "The stars slip past the window."},
		{Visible: true, Tint: 0xe97668, Text: "愿所有的遗憾，都在晚风里释怀", Translation: "Let the evening breeze carry our regrets away."},
		{Visible: true, Text: "再见，昨天"},
	}
	backdrops := []color.Color{color.RGBA{228, 235, 245, 255}, color.RGBA{24, 20, 31, 255}, color.RGBA{224, 225, 232, 255}}
	sheet := image.NewNRGBA(image.Rect(0, 0, 820, 3*100))
	for i, frame := range frames {
		got := renderNativeLyric(t, frame)
		ink := desktopLyricInk(frame.Tint)
		var primary, secondary, tintedSurface int
		asRGB := func(p int) uint32 { return uint32(got.Pix[p])<<16 | uint32(got.Pix[p+1])<<8 | uint32(got.Pix[p+2]) }
		for p := 0; p < len(got.Pix); p += 4 {
			if got.Pix[p+3] == 0 {
				continue
			}
			switch asRGB(p) {
			case ink.primary:
				primary++
			case ink.secondary:
				secondary++
			case ink.paper:
				tintedSurface++
			}
		}
		if primary < 80 || (frame.Translation != "" && secondary < 40) || tintedSurface < 500 {
			t.Fatalf("caption %d failed: primary=%d secondary=%d surface=%d", i, primary, secondary, tintedSurface)
		}
		if got.NRGBAAt(0, 65).A != 0 || got.NRGBAAt(819, 65).A != 0 || got.NRGBAAt(410, 0).A != 0 {
			t.Fatalf("caption %d unexpectedly fills the overlay", i)
		}
		y := i * 100
		draw.Draw(sheet, image.Rect(0, y, 820, y+100), image.NewUniform(backdrops[i]), image.Point{}, draw.Src)
		draw.Draw(sheet, image.Rect(0, y, 820, y+94), got, image.Point{}, draw.Over)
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

func renderNativeLyric(t *testing.T, frame desktopLyricsFrame) *image.NRGBA {
	t.Helper()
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
	w.primaryFont, w.secondFont = newLyricFont(28, 600), newLyricFont(16, 400)
	for _, object := range []uintptr{w.keyBrush, w.primaryFont, w.secondFont} {
		defer lyricDelete.Call(object)
	}
	w.display = frame
	w.draw(dc)
	lyricGDI.NewProc("GdiFlush").Call()
	raw := unsafe.Slice((*byte)(pixels), width*height*4) // BGRA, top-down
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(raw); i += 4 {
		r, g, b := raw[i+2], raw[i+1], raw[i]
		alpha := byte(255)
		if r == 255 && g == 0 && b == 255 {
			r, g, b, alpha = 0, 0, 0, 0
		}
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = r, g, b, alpha
	}
	return out
}
