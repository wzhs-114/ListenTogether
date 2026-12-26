//go:build windows

package main

import (
	"bytes"
	"embed"
	"image"
	"image/draw"
	"image/jpeg"
	"runtime"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The updater must also work when WebView2 itself is unavailable.
// Keep real Win32 buttons for keyboard navigation and screen readers.
//
//go:embed art/*.jpg
var artwork embed.FS

type panel struct {
	title, line, detail, primary, secondary string
}

const (
	cancelID = 2
	heading  = 100
	caption  = 101
	location = 102
	width    = 512
	height   = 342
)

var (
	user         = windows.NewLazySystemDLL("user32.dll")
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	endDialog    = user.NewProc("EndDialog")
	setText      = user.NewProc("SetDlgItemTextW")
	getItem      = user.NewProc("GetDlgItem")
	setPos       = user.NewProc("SetWindowPos")
	deleteObject = gdi.NewProc("DeleteObject")
	selectObject = gdi.NewProc("SelectObject")
)

type rect struct{ x, y, right, bottom int32 }
type drawItem struct {
	class, id, item, action, state uint32
	hwnd, dc                       uintptr
	bounds                         rect
	data                           uintptr
}
type control struct {
	x, y, w, h, size int
	label            string
}

func (p panel) controls() map[int]control {
	items := map[int]control{
		heading:  {16, 79, 480, 38, 23, p.title},
		caption:  {16, 123, 480, 25, 14, p.line},
		location: {38, 151, 436, 23, 12, p.detail},
		cancelID: {461, 12, 36, 36, 21, "关闭"},
	}
	if p.primary != "" {
		x := 198
		if p.secondary != "" {
			x = 262
		}
		items[dialogYes] = control{x, 193, 116, 39, 14, p.primary}
	}
	if p.secondary != "" {
		x := 198
		if p.primary != "" {
			x = 134
		}
		items[dialogNo] = control{x, 193, 116, 39, 14, p.secondary}
	}
	return items
}

// The dialog manager owns tab order and cancellation. Positions are set
// in WM_INITDIALOG using the same DPI as the background, not font units.
func panelTemplate(items map[int]control) []uint16 {
	words := []uint16{0x0800, 0x8208, 0, 0, uint16(len(items)), 0, 0, 250, 160, 0, 0}
	text := func(s string) { words = append(append(words, utf16.Encode([]rune(s))...), 0) }
	text("ListenTogether 更新")
	for _, id := range []int{heading, caption, location, dialogYes, dialogNo, cancelID} {
		item, ok := items[id]
		if !ok {
			continue
		}
		if len(words)%2 != 0 {
			words = append(words, 0)
		}
		style, flags, class := uint16(13), uint16(0x5000), uint16(0x82) // SS_OWNERDRAW
		if id < heading {
			style, flags, class = 11, 0x5001, 0x80
		} // BS_OWNERDRAW | WS_TABSTOP
		words = append(words, style, flags, 0, 0, 0, 0, 1, 1, uint16(id), 0xffff, class)
		text(item.label)
		words = append(words, 0)
	}
	return words
}

type surface struct {
	background *image.RGBA
	night      bool
	dpi        int
}

var coast = sync.OnceValue(func() *surface {
	user.NewProc("SetProcessDPIAware").Call()
	dpi, _, _ := user.NewProc("GetDpiForSystem").Call()
	if dpi == 0 {
		dpi = 96
	}
	hour := time.Now().Hour()
	night := hour < 7 || hour >= 19
	name := "art/dawn.jpg"
	if night {
		name = "art/night.jpg"
	}
	buf, _ := artwork.ReadFile(name)
	src, err := jpeg.Decode(bytes.NewReader(buf))
	if err != nil || src.Bounds() != image.Rect(0, 0, 2*width, 2*height) {
		return nil
	}
	im := image.NewRGBA(src.Bounds())
	draw.Draw(im, im.Bounds(), src, image.Point{}, draw.Src)
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+2] = im.Pix[i+2], im.Pix[i]
	} // BGRX for GDI
	return &surface{im, night, int(dpi)}
})

func (s *surface) px(n int) uintptr { return uintptr((n*s.dpi + 48) / 96) }

func (s *surface) layout(hwnd uintptr, items map[int]control) {
	var pos rect
	user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&pos)))
	w, h := s.px(width), s.px(height)
	setPos.Call(hwnd, 0, uintptr(pos.x+pos.right)/2-w/2, uintptr(pos.y+pos.bottom)/2-h/2, w, h, 0x14)
	corner := s.px(28)
	region, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(0, 0, w+1, h+1, corner, corner)
	if region != 0 {
		if ok, _, _ := user.NewProc("SetWindowRgn").Call(hwnd, region, 0); ok == 0 {
			deleteObject.Call(region)
		}
	}
	for id, c := range items {
		child, _, _ := getItem.Call(hwnd, uintptr(id))
		setPos.Call(child, 0, s.px(c.x), s.px(c.y), s.px(c.w), s.px(c.h), 0x14)
	}
}

// Composite pills onto the 2x artwork before downsampling, so controls
// never have a flat rectangle behind their corners.
func (s *surface) paint(dc uintptr, id int, c control, state uint32) {
	im := s.background.SubImage(image.Rect(c.x*2, c.y*2, (c.x+c.w)*2, (c.y+c.h)*2)).(*image.RGBA)
	if id == dialogYes || id == dialogNo {
		fill, edge := [3]byte{255, 252, 250}, [3]byte{212, 207, 206}
		if s.night {
			fill, edge = [3]byte{51, 51, 79}, [3]byte{92, 92, 122}
		}
		if id == dialogYes {
			fill = [3]byte{255, 126, 99}
			edge = fill
		}
		if state&1 != 0 {
			fill = edge
			if id == dialogYes {
				fill = [3]byte{242, 105, 80}
			}
		}
		if state&0x10 != 0 && state&0x200 == 0 {
			edge = [3]byte{200, 69, 42}
		}
		button := image.NewRGBA(image.Rect(0, 0, c.w*2, c.h*2))
		draw.Draw(button, button.Bounds(), im, im.Rect.Min, draw.Src)
		im = button
		r := c.h
		for y := 0; y < 2*r; y++ {
			for x := 0; x < c.w*2; x++ {
				dx := max(r-x, x-(2*c.w-1-r), 0)
				dy := y - r
				if d := dx*dx + dy*dy; d <= r*r {
					v := fill
					if d > (r-2)*(r-2) {
						v = edge
					}
					i := y*im.Stride + x*4
					im.Pix[i], im.Pix[i+1], im.Pix[i+2] = v[2], v[1], v[0]
				}
			}
		}
	}
	w, h := s.px(c.w), s.px(c.h)
	header := [10]int32{40, int32(im.Stride / 4), int32(-2 * c.h), 32<<16 | 1}
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
	gdi.NewProc("StretchDIBits").Call(dc, 0, 0, w, h, 0, 0, uintptr(2*c.w), uintptr(2*c.h), uintptr(unsafe.Pointer(&im.Pix[0])), uintptr(unsafe.Pointer(&header)), 0, 0xcc0020)
	if c.label == "" {
		return
	}
	color, weight := uintptr(0x38241c), uintptr(600)
	if s.night {
		color = 0xfff9fa
	}
	if id == caption || id == location || id == cancelID {
		color, weight = 0x5e514e, 400
		if s.night {
			color = 0xe8d1ce
		}
	}
	if id == dialogYes {
		color = 0x231724
	}
	if id == cancelID {
		c.label = "×"
	}
	font, _, _ := gdi.NewProc("CreateFontW").Call(-s.px(c.size), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Microsoft YaHei UI"))))
	old, _, _ := selectObject.Call(dc, font)
	gdi.NewProc("SetTextColor").Call(dc, color)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	box := rect{0, 0, int32(w), int32(h)}
	flags := uintptr(0x825) // center, vertically centered, single line, no prefix
	if id == location {
		flags |= 0x4000
	} // DT_PATH_ELLIPSIS
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(c.label))), ^uintptr(0), uintptr(unsafe.Pointer(&box)), flags)
	selectObject.Call(dc, old)
	deleteObject.Call(font)
}

// tick runs only on the dialog thread. Long probes run on a worker, never
// block Windows messages, and never update a dismissed or replaced view.
func showPanel(p panel, tick func() (panel, bool)) int32 {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := coast()
	if s == nil {
		return 2
	}
	items := p.controls()
	template := panelTemplate(items)
	callback := windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case 0x110: // WM_INITDIALOG
			s.layout(hwnd, items)
			if tick != nil {
				tick()
				if id, _, _ := user.NewProc("SetTimer").Call(hwnd, 1, 550, 0); id == 0 {
					endDialog.Call(hwnd, dialogNo)
				}
			}
			return 1
		case 0x113: // WM_TIMER
			if tick == nil {
				return 0
			}
			next, done := tick()
			if done {
				endDialog.Call(hwnd, dialogYes)
				return 1
			}
			if next != p {
				prior := items
				p, items = next, next.controls()
				for id, c := range items {
					if c.label != prior[id].label {
						setText.Call(hwnd, uintptr(id), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(c.label))))
					}
				}
			}
			return 1
		case 0x14: // WM_ERASEBKGND
			s.paint(wp, 0, control{w: width, h: height}, 0)
			return 1
		case 0x2b: // WM_DRAWITEM
			item := *(**drawItem)(unsafe.Pointer(&lp))
			if c, ok := items[int(wp)]; ok {
				s.paint(item.dc, int(wp), c, item.state)
				return 1
			}
		case 0x201: // drag from empty space
			user.NewProc("SendMessageW").Call(hwnd, 0xa1, 2, 0)
			return 1
		case 0x111: // WM_COMMAND
			id := int(wp & 0xffff)
			if _, ok := items[id]; ok && id < heading {
				endDialog.Call(hwnd, uintptr(id))
				return 1
			}
		case 0x10:
			endDialog.Call(hwnd, cancelID)
			return 1
		}
		return 0
	})
	result, _, _ := user.NewProc("DialogBoxIndirectParamW").Call(0, uintptr(unsafe.Pointer(&template[0])), 0, callback, 0)
	return int32(result)
}
