//go:build windows && desktop && production

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

type bridgeTestSink chan desktopLyricsFrame

func (sink bridgeTestSink) Update(frame desktopLyricsFrame, presented func(bool)) {
	if frame.Visible {
		select {
		case sink <- frame:
		default:
		}
	}
	if presented != nil {
		presented(true)
	}
}
func (bridgeTestSink) Close() {}

func TestWailsDesktopLyricsProductionBridge(t *testing.T) {
	if os.Getenv("MUSICPARTY_TEST_WAILS_LYRICS") != "1" {
		t.Skip("opt in to a separate, hidden WebView2 window")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := windows.NewLazySystemDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	if int32(hr) < 0 {
		t.Fatalf("COM initialization failed: %#x", uint32(hr))
	}
	defer ole.NewProc("CoUninitialize").Call()
	const line = "原生桥接合成歌词"
	const tint = 0x527ed7
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><script>
let receipt;
addEventListener('mp:desktop-lyrics-ready', () => {
  receipt = MusicPartyDesktopLyrics({visible:true,text:%q,tint:%d});
});
addEventListener('mp:desktop-lyrics-result', ({detail}) => {
  if (detail.id === receipt && detail.ok) chrome.webview.postMessage('EE'+JSON.stringify({name:'mp:lyrics-test-ack',data:[]}));
});
</script>`, line, tint)
	}))
	defer server.Close()
	received := make(bridgeTestSink, 1)
	result := make(chan desktopLyricsFrame, 1)
	acknowledged := make(chan struct{}, 1)
	relay := desktopLyricsRelay{overlay: received}
	relay.navigate(server.URL)
	opts := buildPlayerWindowOptions(t.TempDir())
	opts.StartHidden, opts.WindowStartState = true, options.Normal
	var initial atomic.Bool
	opts.OnStartup = func(ctx context.Context) {
		relay.publishResult = func(js string) { wailsRuntime.WindowExecJS(ctx, js) }
		wailsRuntime.EventsOn(ctx, desktopLyricsEvent, relay.receive)
		wailsRuntime.EventsOn(ctx, "mp:lyrics-test-ack", func(_ ...any) {
			select {
			case acknowledged <- struct{}{}:
			default:
			}
		})
		go func() {
			select {
			case <-acknowledged:
				result <- <-received
			case <-time.After(12 * time.Second):
				result <- desktopLyricsFrame{}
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
		if got.Text != line || got.Tint != tint {
			t.Fatalf("WebView2 did not dispatch the expected lyric frame: %+v", got)
		}
	default:
		t.Fatal("WebView2 window exited before completing the hidden test")
	}
}
