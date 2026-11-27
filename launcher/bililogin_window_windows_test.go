//go:build windows

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"launcher/pkg/bililogin"
)

func TestBiliLoginNavigationAllowlist(t *testing.T) {
	for _, good := range []string{bililogin.LoginURL, "https://www.bilibili.com/"} {
		if !allowedBiliLoginURL(good) {
			t.Fatalf("expected official origin to be allowed: %s", good)
		}
	}
	for _, bad := range []string{
		"http://passport.bilibili.com/login", "https://passport.bilibili.com:444/login",
		"https://passport.bilibili.com@elsewhere.invalid", "https://elsewhere.invalid@passport.bilibili.com",
		"https://passport.bilibili.com.elsewhere.invalid", "file:///tmp/dir", "about:blank",
	} {
		if allowedBiliLoginURL(bad) {
			t.Fatalf("unexpected URL allowed: %s", bad)
		}
	}
}

func TestBiliLoginChildCanShowItsFirstWindow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestBiliLoginShowWindowHelper$")
	cmd.Env = append(os.Environ(), "MUSICPARTY_BILI_SHOW_WINDOW_HELPER=1")
	prepareBiliLoginProcess(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("login child could not show its window: %v\n%s", err, out)
	}
}

func TestBiliLoginShowWindowHelper(t *testing.T) {
	if os.Getenv("MUSICPARTY_BILI_SHOW_WINDOW_HELPER") != "1" {
		return
	}
	// Same first ShowWindow call as the real child, but not foreground,
	// on screen, or in the taskbar.
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, _ := biliCreateWindow.Call(0x08000080, uintptr(unsafe.Pointer(class)), 0,
		0x00CF0000, 30000, 30000, 400, 300, 0, 0, 0, 0) // WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW, WS_OVERLAPPEDWINDOW
	if hwnd == 0 {
		t.Fatal("could not create the offscreen regression window")
	}
	defer biliDestroyWindow.Call(hwnd)
	if showBiliLoginHWND(hwnd) != nil {
		t.Fatal("the first ShowWindow request was overridden by startup flags")
	}
}

// The opt-in tests below open only hidden WebView2 test windows with new data
// folders. They neither reuse nor query the user's browser or app profiles.
func TestBiliNativeWebViewReadsHttpOnlyFixture(t *testing.T) {
	requireBiliNativeQA(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "SESSDATA", Value: "native-test-session", Path: "/", HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "buvid3", Value: "native-device", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "unrelated", Value: "excluded", Path: "/"})
		fmt.Fprint(w, "<!doctype html><title>Isolated WebView2 fixture</title>")
	}))
	defer server.Close()
	page := biliWindowPage{loginURL: server.URL + "/", cookieURL: server.URL + "/nav",
		allowed: func(s string) bool { return s == server.URL+"/" }}
	var gotReady bool
	var credential string
	pipeIn, pipeOut := io.Pipe()
	if err := runBiliNativeSmoke(t, page, pipeIn, pipeOut, func(event biliWindowEvent) {
		gotReady = gotReady || event.Ready
		if event.Cookie != "" {
			credential = event.Cookie
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !gotReady || credential != "SESSDATA=native-test-session; buvid3=native-device" {
		t.Fatal("native WebView2 did not deliver the allowlisted HttpOnly fixture")
	}
}

func TestBiliNativeOfficialPageRendersInVisibleHostAndCanCancel(t *testing.T) {
	requireBiliNativeQA(t)
	var gotReady, qrDrawn bool
	pipeIn, pipeOut := io.Pipe()
	defer pipeIn.Close()
	defer pipeOut.Close()
	script, _ := windows.UTF16PtrFromString(`[...document.querySelectorAll('canvas')].some(c=>{
		const ctx=c.getContext('2d'); if(!ctx)return false;
		const p=ctx.getImageData(0,0,c.width,c.height).data; let dark=0;
		for(let i=0;i<p.length;i+=4){if(p[i]<80&&p[i+3]===255&&++dark>=200)return true;}
		return false;
	})`)
	handler := combridge.New[biliScriptCallback](biliScriptCallback(func(hr uintptr, result *uint16) uintptr {
		if int32(hr) >= 0 && result != nil && windows.UTF16PtrToString(result) == "true" {
			qrDrawn = true
			_ = pipeOut.Close()
		}
		return 0
	}))
	defer handler.Close()
	page := biliWindowPage{loginURL: bililogin.LoginURL, cookieURL: bililogin.NavURL, allowed: allowedBiliLoginURL,
		visible: true, offscreen: true}
	widgetClass, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_0")
	findChild := biliUser32.NewProc("FindWindowExW")
	page.inspect = func(core *edge.ICoreWebView2, hwnd uintptr) {
		widget, _, _ := findChild.Call(hwnd, 0, uintptr(unsafe.Pointer(widgetClass)), 0)
		widgetVisible, _, _ := biliIsWindowVisible.Call(widget)
		if widget == 0 || widgetVisible == 0 {
			t.Error("login window is open, but its WebView child is hidden")
			_ = pipeOut.Close()
			return
		}
		const coreExecuteScript = 29
		_ = biliCOMCall(unsafe.Pointer(core), coreExecuteScript, uintptr(unsafe.Pointer(script)), handler.Ref())
	}
	if err := runBiliNativeSmoke(t, page, pipeIn, pipeOut, func(event biliWindowEvent) {
		gotReady = gotReady || event.Ready
		if event.Cookie != "" {
			t.Error("official page returned a credential without a scan")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !gotReady || !qrDrawn {
		t.Fatal("official page did not draw a QR code before the timeout")
	}
}

type biliScriptCallback func(uintptr, *uint16) uintptr

func init() {
	combridge.RegisterVTable[combridge.IUnknown, biliScriptCallback]("{49511172-cc67-4bca-9923-137112f4c4cc}",
		func(this, hr uintptr, value *uint16) uintptr {
			return combridge.Resolve[biliScriptCallback](this)(hr, value)
		})
}

func requireBiliNativeQA(t *testing.T) {
	t.Helper()
	if os.Getenv("MUSICPARTY_BILI_NATIVE_QA") != "1" {
		t.Skip("set MUSICPARTY_BILI_NATIVE_QA=1 for the offscreen WebView2 smoke tests")
	}
}

func runBiliNativeSmoke(t *testing.T, page biliWindowPage, pipeIn *io.PipeReader, pipeOut *io.PipeWriter, observe func(biliWindowEvent)) error {
	t.Helper()
	defer pipeIn.Close()
	defer pipeOut.Close()
	kill := time.AfterFunc(25*time.Second, func() { _ = pipeOut.Close() })
	defer kill.Stop()
	profile, err := os.MkdirTemp("", biliProfilePrefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		removeBiliProfile(profile)
		if _, err := os.Stat(profile); !os.IsNotExist(err) {
			t.Error("temporary WebView2 profile was not removed")
		}
	})
	return showBiliWindow(profile, pipeIn, func(event any) error {
		observe(event.(biliWindowEvent))
		return nil
	}, page)
}
