//go:build windows && desktop && production

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type bridgeTestSink chan desktopLyricsFrame

func (sink bridgeTestSink) Update(frame desktopLyricsFrame) {
	if frame.Visible {
		select {
		case sink <- frame:
		default:
		}
	}
}
func (bridgeTestSink) Close() {}

func TestWailsDesktopLyricsProductionBridge(t *testing.T) {
	if os.Getenv("MUSICPARTY_TEST_WAILS_LYRICS") != "1" {
		t.Skip("opt in to a separate, hidden WebView2 window")
	}
	const line = "原生桥接合成歌词"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><script>addEventListener('mp:desktop-lyrics-ready',()=>MusicPartyDesktopLyrics({visible:true,text:'`+line+`'}));</script>`)
	}))
	defer server.Close()
	received := make(bridgeTestSink, 1)
	result := make(chan string, 1)
	relay := desktopLyricsRelay{overlay: received}
	relay.navigate(server.URL)
	opts := buildPlayerWindowOptions(t.TempDir())
	opts.StartHidden, opts.WindowStartState = true, options.Normal
	var initial atomic.Bool
	opts.OnStartup = func(ctx context.Context) {
		wailsRuntime.EventsOn(ctx, desktopLyricsEvent, relay.receive)
		go func() {
			select {
			case frame := <-received:
				result <- frame.Text
			case <-time.After(12 * time.Second):
				result <- ""
			}
			wailsRuntime.Quit(ctx)
		}()
	}
	opts.OnDomReady = func(ctx context.Context) {
		if initial.CompareAndSwap(false, true) {
			wailsRuntime.WindowExecJS(ctx, fmt.Sprintf("window.location.replace(%q);", server.URL))
			return
		}
		wailsRuntime.WindowExecJS(ctx, relay.script())
	}
	if err := wails.Run(opts); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-result:
		if got != line {
			t.Fatalf("official WebView2 did not dispatch the lyric frame: %q", got)
		}
	default:
		t.Fatal("WebView2 window exited before completing the hidden test")
	}
}
