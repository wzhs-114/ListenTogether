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
	Tint        uint32 `json:"tint,omitempty"` // RGB picked once by the shared cover renderer
}

type desktopLyricsOverlay interface {
	Update(desktopLyricsFrame, func(bool))
	Close()
}

// The player already accepts fixed Wails window messages on loopback. Give
// just its current trusted document a rotating token for writing lyric text;
// no new bound methods, public server routes, or credentials are involved.
type desktopLyricsRelay struct {
	mu            sync.Mutex
	overlay       desktopLyricsOverlay
	publishResult func(string)
	origin, token string
	sequence      float64
}

func (r *desktopLyricsRelay) navigate(origin string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.origin, r.token, r.sequence = origin, "", 0
	r.overlay.Update(desktopLyricsFrame{}, nil)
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
	r.overlay.Update(desktopLyricsFrame{}, nil)
	parameters, _ := json.Marshal([]string{r.origin, token, desktopLyricsEvent})
	return `(function ([origin, token, event]) {
  if (location.origin !== origin || location.pathname.startsWith('/__mp/')) return;
  let sequence = 0;
  window.MusicPartyDesktopLyrics = function (frame) {
    if (!window.chrome?.webview) return false;
    const id = ++sequence;
    window.chrome.webview.postMessage('EE' + JSON.stringify({name: event, data: [token, id, frame]}));
    return id;
  };
  window.MusicPartyDesktopLyrics.acknowledge = function ([replyToken, id, ok]) {
    if (replyToken !== token) return;
    window.dispatchEvent(new CustomEvent('mp:desktop-lyrics-result', {detail: {id, ok}}));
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
	var tint uint32
	if color, ok := frame["tint"].(float64); ok && color > 0 && color <= 0xffffff && color == math.Trunc(color) {
		tint = uint32(color)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.token)) != 1 || seq <= r.sequence {
		return
	}
	r.sequence = seq
	next := desktopLyricsFrame{}
	if visible {
		next = desktopLyricsFrame{
			Visible: true, Locked: locked, Text: singleLyricLine(text), Translation: singleLyricLine(translation), Tint: tint,
		}
	}
	r.overlay.Update(next, func(ok bool) {
		if r.publishResult != nil {
			result, _ := json.Marshal([]any{token, seq, ok})
			r.publishResult(`window.MusicPartyDesktopLyrics?.acknowledge?.(` + string(result) + `)`)
		}
	})
}

type lyricInk struct{ outline, primary, secondary uint32 }

func desktopLyricInk(tint uint32) lyricInk {
	if tint == 0 {
		tint = 0x8ba3c0
	}
	return lyricInk{
		outline:   0x141722,
		primary:   mixLyricRGB(0xf6f8fc, tint, 40),
		secondary: mixLyricRGB(0xe0e5ee, tint, 22),
	}
}

func mixLyricRGB(base, color uint32, weight uint32) uint32 {
	var result uint32
	for _, shift := range [...]uint{0, 8, 16} {
		a, b := (base>>shift)&255, (color>>shift)&255
		result |= ((a*(100-weight) + b*weight + 50) / 100) << shift
	}
	return result
}

func singleLyricLine(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text))
}
