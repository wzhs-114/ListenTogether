//go:build windows && desktop && production

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

// PROCESS_MEMORY_COUNTERS_EX2. Sum private resident pages separately from
// committed private bytes. Do not touch the working sets of any process.
func viewFootprint() string {
	info := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
	tree := audioProcessTree()
	var resident, commit uintptr
	var children, skipped int
	for pid := range tree {
		if !ownsPlayerAudio(uint32(os.Getpid()), pid, tree, audioStartTime) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err != nil {
			skipped++
			continue
		}
		var pm struct {
			cb, faults                                                                                      uint32
			peak, working, peakPaged, paged, peakNonpaged, nonpaged, pagefile, peakFile, private, privateWS uintptr
			shared                                                                                          uint64
		}
		pm.cb = uint32(unsafe.Sizeof(pm))
		ok, _, _ := info.Call(uintptr(h), uintptr(unsafe.Pointer(&pm)), uintptr(pm.cb))
		windows.CloseHandle(h)
		if ok == 0 {
			skipped++
			continue
		}
		resident += pm.privateWS
		commit += pm.private
		children++
	}
	return fmt.Sprintf("children=%d skipped=%d privateWS=%.1f MiB commit=%.1f MiB", children, skipped, float64(resident)/1048576, float64(commit)/1048576)
}

func readTarget(view *edge.Chromium) int {
	core, err := view.GetController().GetCoreWebView2()
	if err != nil || core == nil {
		return -1
	}
	defer core.Release()
	unknown := *(**[3]uintptr)(unsafe.Pointer(core))
	var target *view19
	syscall.SyscallN(unknown[0], uintptr(unsafe.Pointer(core)), uintptr(unsafe.Pointer(&view19ID)), uintptr(unsafe.Pointer(&target)))
	if target == nil {
		return -1
	}
	defer syscall.SyscallN(target.methods[2], uintptr(unsafe.Pointer(target)))
	var level int32
	hr, _, _ := syscall.SyscallN(target.methods[119], uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(&level)))
	if int32(hr) < 0 {
		return -1
	}
	return int(level)
}

// Run alone. The parent stays StartHidden throughout. The test drives only
// this window's controller, without minimizing, activating or moving the user's windows.
func TestHiddenMemoryPolicy(t *testing.T) {
	role := os.Getenv("MUSICPARTY_TEST_MEMORY")
	if role != "player" && role != "launcher" {
		t.Skip("opt in with scripts/qa-window-memory.ps1")
	}
	control := os.Getenv("MUSICPARTY_MEMORY_CONTROL") == "1"
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required --mute-audio")
	target := os.Getenv("MUSICPARTY_QA_ROOM")
	if role == "launcher" {
		dist := http.FileServer(http.Dir("frontend/dist"))
		data, err := os.ReadFile("frontend/dist/index.html")
		if err != nil {
			t.Fatal(err)
		}
		stub := `<script>
        const empty=async()=>({});
        window.runtime={EventsOnMultiple:()=>()=>{}};
        window.go={main:{App:{LoadConfig:empty,GetVaultStatus:empty,GetShareAddresses:async()=>[],
          GetServiceStatuses:empty,GetRemoteRoomState:empty,GetBilibiliLoginState:empty}}};
        </script>`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				dist.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, strings.Replace(string(data), "<head>", "<head>"+stub, 1))
		}))
		defer srv.Close()
		target = srv.URL
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		t.Fatal("test requires a loopback room")
	}
	opts := buildPlayerWindowOptions(t.TempDir())
	opts.StartHidden, opts.WindowStartState = true, options.Normal
	opts.Frameless = role == "player"
	var initial atomic.Bool
	done := make(chan error, 1)
	samples := make(chan []any, 8)
	opts.OnStartup = func(ctx context.Context) {
		wr.EventsOn(ctx, "mp:qa-state", func(args ...any) { samples <- args })
	}
	opts.OnDomReady = func(ctx context.Context) {
		if initial.CompareAndSwap(false, true) {
			wr.WindowExecJS(ctx, fmt.Sprintf("location.replace(%q)", target))
			return
		}
		defer wr.Quit(ctx)
		adapter, ok := ctx.Value("frontend").(viewAdapter)
		if !ok {
			done <- fmt.Errorf("missing Wails adapter")
			return
		}
		if role == "player" {
			wr.WindowExecJS(ctx, playerChromeScript)
			// Supply digital silence for the reserved fixture URL only. Keep the real
			// HTMLAudioElement, playback clock, visibility events and room socket.
			wr.WindowExecJS(ctx, `(function(){
                const audio=document.querySelector('audio');
                window.testAudio=audio;
                const url='https://qa-audio.example.invalid/101.wav';
                const data=new ArrayBuffer(44+8000*2*55),v=new DataView(data);
                for(const [i,n] of [[0,0x46464952],[4,data.byteLength-8],[8,0x45564157],[12,0x20746d66],[16,16],[20,65537],[24,8000],[28,16000],[32,1048578],[36,0x61746164],[40,data.byteLength-44]])v.setUint32(i,n,true);
                const local=URL.createObjectURL(new Blob([data],{type:'audio/wav'}));
                for(const prop of ['src','currentSrc']){
                    const def=Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype,prop);
                    Object.defineProperty(audio,prop,{get(){const s=def.get.call(this);return s===local?url:s},
                        set(s){def.set.call(this,s===url?local:s)}});
                }
            })()`)
			wr.WindowExecJS(ctx, `(function enter(){
                const pwd=document.querySelector('#entry-password'),name=document.querySelector('#entry-name');
                if(!pwd||!name){setTimeout(enter,100);return}
                for(const [input,text] of [[pwd,'qa-room-local-only'],[name,'MemoryQA']]){input.value=text;input.dispatchEvent(new Event('input',{bubbles:true}))}
                document.querySelector('.entry-form button[type=submit]')?.click();
             })()`)
		}
		stages := []struct {
			name              string
			minimized, active bool
			delay             time.Duration
			want              int
		}{
			{"visible", false, true, 5 * time.Second, 0},
			{"inactive", false, false, 7 * time.Second, 1},
			{"minimized", true, false, 7 * time.Second, 1},
			{"restored", false, true, 2 * time.Second, 0},
		}
		var start float64
		for i, stage := range stages {
			adapter.WithListenTogetherView(func(hwnd uintptr, view *edge.Chromium) {
				if i == 0 {
					installMemoryPolicy(hwnd, view)
				}
				if ownedView != nil {
					ownedView.apply(stage.minimized, stage.active)
					if control {
						// Same visibility transitions as the experiment, no low-memory request.
						ownedView.cancelTimer()
					}
				}
			})
			time.Sleep(stage.delay)
			level := make(chan int, 1)
			adapter.WithListenTogetherView(func(hwnd uintptr, view *edge.Chromium) { level <- readTarget(view) })
			wr.WindowExecJS(ctx, `chrome.webview.postMessage('EE'+JSON.stringify({name:'mp:qa-state',data:[document.hidden,!!document.querySelector('#invite-url,.room-header'),!!document.querySelector('.console-stage'),document.querySelector('audio')===window.testAudio&&!window.testAudio?.paused?window.testAudio.currentTime:0]}))`)
			select {
			case s := <-samples:
				got := <-level
				fmt.Println(role, stage.name, "level", got, "[hidden mounted stage seconds]", s, viewFootprint())
				want := stage.want
				if control {
					want = 0
				}
				if got != want || len(s) != 4 || s[1] != true || s[0] != stage.minimized {
					done <- fmt.Errorf("unexpected state in %s", stage.name)
					return
				}
				if role == "player" {
					pos, _ := s[3].(float64)
					if pos <= start || s[2] == stage.minimized {
						done <- fmt.Errorf("player did not follow visibility or continue playing")
						return
					}
					start = pos
				}
			case <-time.After(5 * time.Second):
				done <- fmt.Errorf("no JS response in %s", stage.name)
				return
			}
		}
		done <- nil
	}
	if err := wails.Run(opts); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
