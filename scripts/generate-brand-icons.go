// Run from the repository root: go run ./scripts/generate-brand-icons.go
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const (
	samples      = 8 // Samples along each axis of an output pixel.
	cornerRadius = 0.23
	coralLight   = 0xf47b5f
	coral        = 0xe8654a
	coralDark    = 0xca4631
	glow         = 0xffe0d2
	ivory        = 0xfffdfb
	warmShadow   = 0x752519
)

// AudioLines endpoints in its original 24 by 24 view box.
var audioLines = [...]bar{
	{2, 10, 14}, {6, 7, 17}, {10, 3, 21}, {14, 8, 18}, {18, 5, 19}, {22, 10, 14},
}

type bar struct{ x, top, bottom float64 }
type rgb struct{ r, g, b float64 }

func color(hex int) rgb {
	return rgb{float64(hex >> 16), float64(hex >> 8 & 255), float64(hex & 255)}
}

func mix(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func clamp(x float64) float64 { return math.Max(0, math.Min(1, x)) }
func cube(x float64) float64  { return x * x * x }

// Use the same inset and scale for the SVG and the full-resolution PNGs.
func waveCoord(x float64) float64 { return 0.14 + x*0.03 }

func panelColor(x, y float64) rgb {
	t := clamp((x + y) / 2)
	base := mix(color(coral), color(coralDark), 2*t-1)
	if t < 0.5 {
		base = mix(color(coralLight), color(coral), 2*t)
	}
	dx, dy := (x-0.35)/0.68, (y-0.02)/0.56
	fade := clamp(1 - math.Sqrt(dx*dx+dy*dy))
	return mix(base, color(glow), 0.26*fade*fade*(3-2*fade))
}

// Each corner is a quarter of a cubic superellipse. The middle of each
// edge stays flat, and the corner curvature tapers smoothly into that edge.
func insidePanel(x, y, inset float64) bool {
	x, y = math.Abs(x-0.5), math.Abs(y-0.5)
	dx := math.Max(0, x-(0.5-cornerRadius))
	dy := math.Max(0, y-(0.5-cornerRadius))
	return cube(dx)+cube(dy) <= cube(cornerRadius-inset)
}

func render(size int, desktop, fullBleed bool) *image.NRGBA {
	width := float64(size)
	if desktop {
		width *= 0.90
	}
	// Snap the very small Windows frames to pixel columns.
	switch size {
	case 16:
		width = 14
	case 24:
		width = 22
	}
	margin := (float64(size) - width) / 2
	rim := math.Min(1.5, 0.015*width) / width
	wave := make([]bar, 0, len(audioLines))
	for i, line := range audioLines {
		if size == 16 && i == 3 {
			continue
		}
		x := margin + width*waveCoord(line.x)
		if size <= 32 {
			x = math.Floor(x) + 0.5
		}
		wave = append(wave, bar{x, margin + width*waveCoord(line.top), margin + width*waveCoord(line.bottom)})
	}
	if size == 16 {
		for i := range wave {
			wave[i].x = 3.5 + 2*float64(i)
		}
	}
	waveRadius := math.Max(0.60, 0.0345*width)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// Ordered dither breaks up 8-bit gradient bands without adding random noise.
	dither := [4][4]int{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var sum rgb
			var alpha float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					x := float64(px) + (float64(sx)+0.5)/samples
					y := float64(py) + (float64(sy)+0.5)/samples
					u, v := (x-margin)/width, (y-margin)/width
					if fullBleed || insidePanel(u, v, 0) {
						c := panelColor(u, v)
						if !fullBleed && !insidePanel(u, v, rim) {
							c = mix(c, color(glow), 0.27*(1-v))
							c = mix(c, color(warmShadow), 0.17*v)
						}
						c = paintWave(c, wave, x, y, waveRadius, size > 24)
						alpha++
						sum.r += c.r
						sum.g += c.g
						sum.b += c.b
					} else if desktop && size >= 48 {
						// Expanded, shifted contours give a faint shadow with finite extent.
						a := shadowAlpha(u, v-0.015)
						c := color(warmShadow)
						alpha += a
						sum.r += a * c.r
						sum.g += a * c.g
						sum.b += a * c.b
					}
				}
			}
			a := uint8(math.Round(255 * alpha / (samples * samples)))
			if a != 0 {
				d := (float64(dither[py%4][px%4]) - 7.5) / 16
				pixel := img.Pix[img.PixOffset(px, py):]
				pixel[0] = uint8(math.Round(sum.r/alpha + d))
				pixel[1] = uint8(math.Round(sum.g/alpha + d))
				pixel[2] = uint8(math.Round(sum.b/alpha + d))
				pixel[3] = a
			}
		}
	}
	return img
}

func shadowAlpha(u, v float64) float64 {
	x, y := math.Abs(u-0.5), math.Abs(v-0.5)
	if x > 0.532 || y > 0.532 {
		return 0
	}
	flat := 0.5 - cornerRadius
	distance := math.Cbrt(cube(math.Max(0, x-flat))+cube(math.Max(0, y-flat))) - cornerRadius
	fade := clamp(1 - distance/0.032)
	return 0.15 * fade * fade
}

func paintWave(base rgb, wave []bar, x, y, radius float64, shadow bool) rgb {
	for _, line := range wave {
		dx := math.Abs(x - line.x)
		if dx > radius {
			continue
		}
		dy := math.Max(0, math.Max(line.top-y, y-line.bottom))
		if dx*dx+dy*dy <= radius*radius {
			return color(ivory)
		}
		if shadow {
			shift := radius * 0.22
			dy = math.Max(0, math.Max(line.top+shift-y, y-line.bottom-shift))
			if dx*dx+dy*dy <= radius*radius {
				return mix(base, color(warmShadow), 0.16)
			}
		}
	}
	return base
}

func encodePNG(img *image.NRGBA) []byte {
	var buf bytes.Buffer
	check(png.Encode(&buf, img))
	return buf.Bytes()
}

func windowsICO() []byte {
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	const headerBytes, entryBytes = 6, 16
	directory := make([]byte, headerBytes+entryBytes*len(sizes))
	binary.LittleEndian.PutUint16(directory[2:], 1) // ICON, not CURSOR
	binary.LittleEndian.PutUint16(directory[4:], uint16(len(sizes)))
	var frames bytes.Buffer
	for i, size := range sizes {
		frame := encodePNG(render(size, true, false))
		entry := directory[headerBytes+entryBytes*i:]
		entry[0], entry[1] = byte(size%256), byte(size%256) // 0 encodes 256px.
		binary.LittleEndian.PutUint16(entry[4:], 1)         // Color planes.
		binary.LittleEndian.PutUint16(entry[6:], 32)        // RGBA.
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(frame)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(directory)+frames.Len()))
		frames.Write(frame)
	}
	return append(directory, frames.Bytes()...)
}

func faviconSVG() string {
	var wave strings.Builder
	for _, line := range audioLines {
		fmt.Fprintf(&wave, "M%.0f %.0fv%.0f", 1000*waveCoord(line.x), 1000*waveCoord(line.top), 30*(line.bottom-line.top))
	}
	// Approximate the same superellipse with cubic segments for native SVG
	// rendering. The control points match the arc at its diagonal midpoint.
	r := cornerRadius * 1000
	k := r * (math.Cbrt(0.5) - 0.5) / 0.375
	l, h := r-k, 1000-r+k
	shape := fmt.Sprintf("M%g 0H%gC%.2f 0 1000 %.2f 1000 %gV%gC1000 %.2f %.2f 1000 %g 1000H%gC%.2f 1000 0 %.2f 0 %gV%gC0 %.2f %.2f 0 %g 0Z",
		r, 1000-r, h, l, r, 1000-r, h, h, 1000-r, r, l, h, 1000-r, r, l, l, r)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 1000">
  <defs>
    <path id="tile" d="%s"/>
    <clipPath id="edge"><use href="#tile"/></clipPath>
    <linearGradient id="coral" x1="0" y1="0" x2="1" y2="1">
      <stop stop-color="#%06X"/><stop offset=".5" stop-color="#%06X"/><stop offset="1" stop-color="#%06X"/>
    </linearGradient>
    <radialGradient id="glow" cx="0" cy="0" r="1" gradientUnits="userSpaceOnUse" gradientTransform="translate(350 20) scale(680 560)" stop-color="#%06X">
      <stop stop-color="inherit" stop-opacity=".26"/><stop offset=".25" stop-color="inherit" stop-opacity=".2194"/>
      <stop offset=".5" stop-color="inherit" stop-opacity=".13"/><stop offset=".75" stop-color="inherit" stop-opacity=".0406"/>
      <stop offset="1" stop-color="inherit" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="rim" x2="0" y2="1">
      <stop stop-color="#%06X" stop-opacity=".27"/><stop offset="1" stop-color="#%06X" stop-opacity=".17"/>
    </linearGradient>
    <path id="wave" d="%s" fill="none" stroke-width="69" stroke-linecap="round"/>
  </defs>
  <use href="#tile" fill="url(#coral)"/>
  <use href="#tile" fill="url(#glow)"/>
  <use href="#tile" fill="none" stroke="url(#rim)" stroke-width="20" clip-path="url(#edge)"/>
  <use href="#wave" transform="translate(0 7.59)" stroke="#%06X" opacity=".16"/>
  <use href="#wave" stroke="#%06X"/>
</svg>
`, shape, coralLight, coral, coralDark, glow, glow, warmShadow, wave.String(), warmShadow, ivory)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write(path string, data []byte) {
	check(os.MkdirAll(filepath.Dir(path), 0755))
	check(os.WriteFile(path, data, 0644))
	fmt.Println(path)
}

func main() {
	_, err := os.Stat("launcher/wails.json")
	check(err)
	write("launcher/build/appicon.png", encodePNG(render(1024, true, false)))
	write("launcher/build/windows/icon.ico", windowsICO())
	const public = "music-party-web/public/icons/"
	write(public+"apple-touch-icon.png", encodePNG(render(180, false, true)))
	for _, size := range []int{192, 512} {
		write(fmt.Sprintf("%sicon-%d.png", public, size), encodePNG(render(size, false, false)))
	}
	svg := faviconSVG()
	write(public+"listen-together.svg", []byte(svg))
	const goSource = `// Code generated by scripts/generate-brand-icons.go. DO NOT EDIT.

package branding

// Favicon is the self-contained SVG used by the playback transition pages.
const Favicon = "data:image/svg+xml;base64,%s"
`
	write("launcher/pkg/branding/favicon.go", []byte(fmt.Sprintf(goSource, base64.StdEncoding.EncodeToString([]byte(svg)))))
}
