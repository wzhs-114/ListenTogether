package main

import (
	"strings"
	"testing"
)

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
	r.receive(token, float64(2), map[string]any{"visible": true, "locked": true, "text": "one\ntwo"})
	r.receive(token, float64(1), map[string]any{"visible": false})
	if f := sink.frames[len(sink.frames)-1]; !f.Visible || !f.Locked || f.Text != "one two" {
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
