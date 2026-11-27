package main

import (
	"crypto/subtle"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"unicode"
)

const desktopLyricsEvent = "mp:desktop-lyrics"

type desktopLyricsFrame struct {
	Visible     bool   `json:"visible"`
	Locked      bool   `json:"locked"`
	Text        string `json:"text"`
	Translation string `json:"translation"`
}

type desktopLyricsOverlay interface {
	Update(desktopLyricsFrame)
	Close()
}

// The player already accepts fixed Wails window messages on loopback. Give
// just its current trusted document a rotating token for writing lyric text;
// no new bound methods, public server routes, or credentials are involved.
type desktopLyricsRelay struct {
	mu            sync.Mutex
	overlay       desktopLyricsOverlay
	origin, token string
	sequence      float64
}

func (r *desktopLyricsRelay) navigate(origin string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.origin, r.token, r.sequence = origin, "", 0
	r.overlay.Update(desktopLyricsFrame{})
}

func (r *desktopLyricsRelay) script() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.origin == "" {
		return ""
	}
	token, err := newPlayerToken()
	if err != nil {
		return ""
	}
	r.token, r.sequence = token, 0
	r.overlay.Update(desktopLyricsFrame{})
	parameters, _ := json.Marshal([]string{r.origin, token, desktopLyricsEvent})
	return `(function ([origin, token, event]) {
  if (location.origin !== origin || location.pathname.startsWith('/__mp/')) return;
  let sequence = 0;
  window.MusicPartyDesktopLyrics = function (frame) {
    if (!window.chrome?.webview) return false;
    window.chrome.webview.postMessage('EE' + JSON.stringify({name: event, data: [token, ++sequence, frame]}));
    return true;
  };
  window.dispatchEvent(new Event('mp:desktop-lyrics-ready'));
})(` + string(parameters) + `)`
}

func (r *desktopLyricsRelay) receive(args ...any) {
	if len(args) != 3 {
		return
	}
	token, ok := args[0].(string)
	seq, validSequence := args[1].(float64)
	frame, validFrame := args[2].(map[string]any)
	if !ok || !validSequence || !validFrame || seq != math.Trunc(seq) || seq > 1<<53 {
		return
	}
	visible, ok := frame["visible"].(bool)
	if !ok {
		return
	}
	locked, _ := frame["locked"].(bool)
	text, _ := frame["text"].(string)
	translation, _ := frame["translation"].(string)
	if len(text) > 1200 || len(translation) > 1200 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.token)) != 1 || seq <= r.sequence {
		return
	}
	r.sequence = seq
	if !visible {
		r.overlay.Update(desktopLyricsFrame{})
		return
	}
	r.overlay.Update(desktopLyricsFrame{
		Visible: true, Locked: locked, Text: singleLyricLine(text), Translation: singleLyricLine(translation),
	})
}

func singleLyricLine(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text))
}
