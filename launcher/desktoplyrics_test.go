package main

import (
	"math"
	"strings"
	"testing"
)

func TestDesktopLyricsInkMaintainsReadingContrast(t *testing.T) {
	luminance := func(c uint32) float64 {
		channel := func(shift uint) float64 {
			x := float64(c>>shift&255) / 255
			if x < 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return .2126*channel(16) + .7152*channel(8) + .0722*channel(0)
	}
	for _, tint := range []uint32{0, 1, 0xffffff, 0xff0000, 0x00ff00, 0x0000ff, 0xe97668, 0x5b8bdb} {
		p := desktopLyricInk(tint)
		for _, foreground := range []uint32{p.primary, p.secondary} {
			if ratio := (luminance(foreground) + .05) / (luminance(p.outline) + .05); ratio < 4.5 {
				t.Errorf("tint %06x resulted in %.2f:1 contrast", tint, ratio)
			}
		}
	}
}

type lyricTestSink struct{ frames []desktopLyricsFrame }

func (s *lyricTestSink) Update(frame desktopLyricsFrame) { s.frames = append(s.frames, frame) }
func (*lyricTestSink) Close()                            {}

func TestDesktopLyricsOnlyAcceptsCurrentDocumentAndLatestFrame(t *testing.T) {
	sink := &lyricTestSink{}
	r := desktopLyricsRelay{overlay: sink}
	r.navigate("http://127.0.0.1:48452")
	if js := r.script(); !strings.Contains(js, "location.origin !== origin") || !strings.Contains(js, "http://127.0.0.1:48452") {
		t.Fatal("bridge was not scoped to the room's exact local origin")
	}
	token := r.token
	r.receive("another-app", float64(400), map[string]any{"visible": true, "text": "not trusted"})
	r.receive(token, float64(2), map[string]any{"visible": true, "locked": true, "text": "one\ntwo", "tint": float64(0x5b8bdd)})
	r.receive(token, float64(1), map[string]any{"visible": false})
	if f := sink.frames[len(sink.frames)-1]; !f.Visible || !f.Locked || f.Text != "one two" || f.Tint != 0x5b8bdd {
		t.Fatalf("wrong desktop lyric frame: %+v", f)
	}
	r.navigate("http://127.0.0.1:48453")
	r.script()
	r.receive(token, float64(5), map[string]any{"visible": true, "text": "old"})
	if sink.frames[len(sink.frames)-1].Visible {
		t.Fatal("old room can still change the overlay")
	}
	r.receive(r.token, float64(1), map[string]any{"visible": true, "text": "new"})
	r.receive(r.token, float64(2), map[string]any{"visible": false})
	if sink.frames[len(sink.frames)-1].Visible {
		t.Fatal("closing desktop lyrics did not hide the overlay")
	}
}
