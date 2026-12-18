//go:build windows && desktop && production

package main

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

// Run alone: Wails owns the UI thread. Generate only digital silence in an
// isolated WebView2 profile and read the actual Core Audio metadata back.
func TestPlayerAudioSessionBridge(t *testing.T) {
	if os.Getenv("MUSICPARTY_TEST_AUDIO_BRAND") != "1" {
		t.Skip("opt in to hidden WebView2 audio test")
	}
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	opts := buildPlayerWindowOptions(t.TempDir())
	opts.StartHidden, opts.WindowStartState = true, options.Normal
	result := make(chan string, 1)
	stop := watchPlayerAudioSessions()
	defer stop()
	opts.OnStartup = func(ctx context.Context) {
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer wailsRuntime.Quit(ctx)
			if err := windows.CoInitializeEx(0, 0); err != nil {
				result <- "reader COM unavailable"
				return
			}
			defer windows.CoUninitialize()
			state := "no active owned session"
			end := time.Now().Add(15 * time.Second)
			for time.Now().Before(end) {
				time.Sleep(400 * time.Millisecond)
				visitPlayerSessions(func(c *audioCOM) {
					if state == "" {
						return
					}
					state = "session found, waiting for both fields"
					if c.metadata(4) == playerAudioName && c.metadata(6) == path {
						state = ""
					}
				})
				if state == "" {
					break
				}
			}
			result <- state
		}()
	}
	opts.OnDomReady = func(ctx context.Context) {
		wailsRuntime.WindowExecJS(ctx, `window.qaAudio=new AudioContext();
        const node=qaAudio.createBufferSource();
        node.buffer=qaAudio.createBuffer(1,44100,44100);
        node.loop=true;node.connect(qaAudio.destination);node.start();qaAudio.resume();`)
	}
	if err := wails.Run(opts); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-result:
		if msg != "" {
			t.Fatal(msg)
		}
	default:
		t.Fatal("hidden WebView2 exited before readback")
	}
}
