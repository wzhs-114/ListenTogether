//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"launcher/pkg/bililogin"
)

const (
	biliProfileEnv    = "MUSICPARTY_BILIBILI_LOGIN_PROFILE"
	biliProfilePrefix = "ListenTogether-Bilibili-login-"
)

type biliWindowEvent struct {
	Ready  bool   `json:"ready,omitempty"`
	Cookie string `json:"cookie,omitempty"`
}

func openBiliLogin(ctx context.Context, ready func()) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errBiliWindow
	}
	profile, err := os.MkdirTemp("", biliProfilePrefix)
	if err != nil {
		return "", errBiliWindow
	}
	defer removeBiliProfile(profile)

	cmd := exec.CommandContext(ctx, exe, biliLoginWindowFlag)
	prepareBiliLoginProcess(cmd)
	cmd.Env = append(os.Environ(), biliProfileEnv+"="+profile)
	// EOF also dismisses the native window if its launcher goes away.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", errBiliWindow
	}
	defer stdin.Close()
	cmd.Cancel = stdin.Close
	cmd.WaitDelay = 5 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "", errBiliWindow
	}
	var cookie string
	scan := bufio.NewScanner(stdout)
	for scan.Scan() {
		var event biliWindowEvent
		if json.Unmarshal(scan.Bytes(), &event) != nil {
			continue
		}
		if event.Ready {
			ready()
		}
		if event.Cookie != "" {
			cookie = event.Cookie
		}
	}
	_ = stdout.Close()
	if err := cmd.Wait(); err != nil || scan.Err() != nil {
		return "", errBiliWindow
	}
	return cookie, nil
}

func prepareBiliLoginProcess(cmd *exec.Cmd) {
	// Suppress a console without setting STARTUPINFO.wShowWindow to SW_HIDE.
	// The latter overrides the first ShowWindow of a Windows GUI process.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

func removeBiliProfile(path string) {
	// Callers only pass the path just created by MkdirTemp. Check the
	// directory boundary again before recursively removing it.
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Dir(path), filepath.Clean(os.TempDir())) ||
		!strings.HasPrefix(filepath.Base(path), biliProfilePrefix) {
		return
	}
	for attempt := 0; attempt < 10; attempt++ {
		if os.RemoveAll(path) == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func runBiliLoginChild() error {
	for _, stream := range []*os.File{os.Stdin, os.Stdout} {
		kind, err := windows.GetFileType(windows.Handle(stream.Fd()))
		if err != nil || kind != windows.FILE_TYPE_PIPE {
			return errBiliWindow
		}
	}
	profile := os.Getenv(biliProfileEnv)
	if !filepath.IsAbs(profile) || !strings.EqualFold(filepath.Dir(profile), filepath.Clean(os.TempDir())) ||
		!strings.HasPrefix(filepath.Base(profile), biliProfilePrefix) {
		return errBiliWindow
	}
	resolved, err := filepath.EvalSymlinks(profile)
	if err != nil || !strings.EqualFold(resolved, profile) {
		return errBiliWindow
	}
	if entries, err := os.ReadDir(profile); err != nil || len(entries) != 0 {
		return errBiliWindow
	}
	// The launcher normally removes this after the child exits. Also try
	// locally so an orderly close after losing the parent pipe does not
	// leave an authenticated browsing profile behind.
	defer removeBiliProfile(profile)
	output := json.NewEncoder(os.Stdout)
	return showBiliWindow(profile, os.Stdin, output.Encode, biliWindowPage{
		loginURL: bililogin.LoginURL, cookieURL: bililogin.NavURL, allowed: allowedBiliLoginURL, visible: true,
	})
}

var (
	biliUser32          = windows.NewLazySystemDLL("user32.dll")
	biliRegisterClass   = biliUser32.NewProc("RegisterClassExW")
	biliUnregisterClass = biliUser32.NewProc("UnregisterClassW")
	biliCreateWindow    = biliUser32.NewProc("CreateWindowExW")
	biliDestroyWindow   = biliUser32.NewProc("DestroyWindow")
	biliDefWindowProc   = biliUser32.NewProc("DefWindowProcW")
	biliShowWindow      = biliUser32.NewProc("ShowWindow")
	biliIsWindowVisible = biliUser32.NewProc("IsWindowVisible")
	biliLoadCursor      = biliUser32.NewProc("LoadCursorW")
	biliLoadImage       = biliUser32.NewProc("LoadImageW")
	biliGetMetrics      = biliUser32.NewProc("GetSystemMetrics")
	biliDestroyIcon     = biliUser32.NewProc("DestroyIcon")
	biliPostMessage     = biliUser32.NewProc("PostMessageW")
	biliGetMessage      = biliUser32.NewProc("GetMessageW")
	biliTranslate       = biliUser32.NewProc("TranslateMessage")
	biliDispatch        = biliUser32.NewProc("DispatchMessageW")
	biliSetTimer        = biliUser32.NewProc("SetTimer")
	biliKillTimer       = biliUser32.NewProc("KillTimer")
)

type biliWindowClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	smallIcon                          uintptr
}

func loadBiliWindowIcon(module windows.Handle, widthMetric, heightMetric uintptr) uintptr {
	const wailsIconGroup = 3 // Wails v2's application icon group in the EXE.
	const imageIcon = 1
	width, _, _ := biliGetMetrics.Call(widthMetric)
	height, _, _ := biliGetMetrics.Call(heightMetric)
	// Plain go test binaries have no Wails resources. LoadImageW returns 0
	// in that case, which is also a valid icon value for RegisterClassExW.
	icon, _, _ := biliLoadImage.Call(uintptr(module), wailsIconGroup, imageIcon, width, height, 0)
	return icon
}

type biliMessage struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

const (
	biliWMSize  = 0x0005
	biliWMMove  = 0x0003
	biliWMClose = 0x0010
	biliWMTimer = 0x0113
	biliTimerID = 1
)

type biliNativeWindow struct {
	chromium *edge.Chromium
	embedded bool
	closing  bool
	ready    bool
	pending  bool
	failure  bool
	read     func() error
	result   string
}

func (w *biliNativeWindow) close() {
	w.closing = true
}

func (w *biliNativeWindow) windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case biliWMClose:
		w.close()
		return 0
	case biliWMSize:
		if w.embedded && !w.closing && wParam != 1 { // SIZE_MINIMIZED
			w.chromium.Resize()
		}
	case biliWMMove:
		if w.embedded && !w.closing {
			_ = w.chromium.NotifyParentWindowPositionChanged()
		}
	case biliWMTimer:
		if wParam == biliTimerID && w.ready && !w.pending && !w.closing {
			w.pending = true
			if w.read() != nil {
				w.failure = true
				w.close()
			}
		}
		return 0
	}
	result, _, _ := biliDefWindowProc.Call(hwnd, message, wParam, lParam)
	return result
}

// Only the fixed official page above is used by the launcher. The parameters
// allow the same native WebView code to be tested with a hidden fixture.
type biliWindowPage struct {
	loginURL, cookieURL string
	allowed             func(string) bool
	visible             bool
	offscreen           bool // Used only by the visible-window regression test.
	inspect             func(*edge.ICoreWebView2, uintptr)
}

func showBiliWindow(profile string, parent io.Reader, output func(any) error, page biliWindowPage) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Wails' edge package initializes COM on the main thread. This function
	// also supports isolated callers running their own native test thread.
	comErr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	if comErr != nil && comErr != windows.Errno(windows.S_FALSE) {
		return errBiliWindow
	}
	defer windows.CoUninitialize()
	w := &biliNativeWindow{chromium: edge.NewChromium()}
	w.chromium.DataPath = profile                           // The bundled Go loader ignores profile overrides.
	w.chromium.SetErrorCallback(func(error) { os.Exit(1) }) // Contained to this child.
	w.chromium.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	w.chromium.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2NavigationCompletedEventArgs) {
		if w.ready || w.closing {
			return
		}
		var ok int32
		if biliCOMCall(unsafe.Pointer(args), navCompletedGetSuccess, uintptr(unsafe.Pointer(&ok))) != nil || ok == 0 {
			w.failure = true
			w.close()
			return
		}
		w.ready = true
		_ = output(biliWindowEvent{Ready: true})
	}
	w.chromium.ProcessFailedCallback = func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2ProcessFailedEventArgs) {
		kind, _ := args.GetProcessFailedKind()
		if kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED ||
			kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED ||
			kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_UNRESPONSIVE {
			w.failure = true
			w.close()
		}
	}

	var module windows.Handle
	if windows.GetModuleHandleEx(0x2, nil, &module) != nil { // GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT
		return errBiliWindow
	}
	class, _ := windows.UTF16PtrFromString("ListenTogetherBilibiliLogin")
	title, _ := windows.UTF16PtrFromString("ListenTogether · B 站官方扫码登录")
	cursor, _, _ := biliLoadCursor.Call(0, 32512)   // IDC_ARROW
	icon := loadBiliWindowIcon(module, 11, 12)      // SM_CXICON, SM_CYICON
	smallIcon := loadBiliWindowIcon(module, 49, 50) // SM_CXSMICON, SM_CYSMICON
	if icon != 0 {
		defer biliDestroyIcon.Call(icon)
	}
	if smallIcon != 0 {
		defer biliDestroyIcon.Call(smallIcon)
	}
	wc := biliWindowClass{
		size: uint32(unsafe.Sizeof(biliWindowClass{})), proc: windows.NewCallback(w.windowProc),
		instance: uintptr(module), cursor: cursor, background: 6, className: class, icon: icon, smallIcon: smallIcon,
	}
	if classID, _, _ := biliRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); classID == 0 {
		return errBiliWindow
	}
	defer biliUnregisterClass.Call(uintptr(unsafe.Pointer(class)), uintptr(module))
	const useDefault = 0x80000000
	exStyle, pos := uintptr(0), uintptr(useDefault)
	if page.offscreen {
		exStyle, pos = 0x08000080, 30000 // WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW
	}
	hwnd, _, _ := biliCreateWindow.Call(exStyle, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		0x00CF0000, pos, pos, 1120, 740, 0, 0, uintptr(module), 0) // WS_OVERLAPPEDWINDOW
	if hwnd == 0 {
		return errBiliWindow
	}
	defer biliDestroyWindow.Call(hwnd)
	go func() {
		var b [1]byte
		_, _ = parent.Read(b[:])
		biliPostMessage.Call(hwnd, biliWMClose, 0, 0)
	}()

	w.chromium.Embed(hwnd)
	w.embedded = true
	controller := w.chromium.GetController()
	defer func() {
		w.chromium.ShuttingDown()
		_ = biliCOMCall(unsafe.Pointer(controller), controllerClose)
	}()
	if w.closing {
		return nil
	}
	core, err := controller.GetCoreWebView2()
	if err != nil {
		return errBiliWindow
	}
	defer core.Release()
	settings, err := w.chromium.GetSettings()
	if err != nil {
		return errBiliWindow
	}
	defer settings.Release()
	for _, disable := range []func(bool) error{
		settings.PutIsWebMessageEnabled, settings.PutAreHostObjectsAllowed,
		settings.PutAreDevToolsEnabled, settings.PutAreDefaultContextMenusEnabled,
		settings.PutIsStatusBarEnabled,
	} {
		if disable(false) != nil {
			return errBiliWindow
		}
	}
	if s4 := settings.GetICoreWebView2Settings4(); s4 != nil {
		_ = s4.PutIsPasswordAutosaveEnabled(false)
		_ = s4.PutIsGeneralAutofillEnabled(false)
		_ = biliCOMCall(unsafe.Pointer(s4), comRelease)
	}
	removeGuards, err := guardBiliNavigation(core, page.allowed)
	if err != nil {
		return errBiliWindow
	}
	defer removeGuards()
	cookieManager, err := w.chromium.GetCookieManager()
	if err != nil {
		return errBiliWindow
	}
	defer cookieManager.Release()
	completed := combridge.New[biliCookieCallback](biliCookieCallback(func(code uintptr, list *edge.ICoreWebView2CookieList) uintptr {
		w.pending = false
		if w.closing {
			return 0
		}
		if int32(code) < 0 || list == nil {
			w.failure = true
			w.close()
		} else if cookie := readBiliCookies(list); cookie != "" {
			w.result = cookie
			w.close()
		}
		return 0
	}))
	defer completed.Close()
	uri, _ := windows.UTF16PtrFromString(page.cookieURL)
	w.read = func() error {
		if page.inspect != nil {
			page.inspect(core, hwnd)
		}
		return biliCOMCall(unsafe.Pointer(cookieManager), cookieManagerGetCookies, uintptr(unsafe.Pointer(uri)), completed.Ref())
	}
	w.chromium.Resize()
	if err := core.Navigate(page.loginURL); err != nil {
		return errBiliWindow
	}
	if page.visible {
		if err := showBiliLoginHWND(hwnd); err != nil {
			return err
		}
		// Embedding in a hidden parent leaves the WebView controller hidden
		// even after ShowWindow makes the native frame visible.
		if err := w.chromium.Show(); err != nil {
			return errBiliWindow
		}
	}
	timer, _, _ := biliSetTimer.Call(hwnd, biliTimerID, 900, 0)
	if timer == 0 {
		return errBiliWindow
	}
	defer biliKillTimer.Call(hwnd, timer)
	for !w.closing {
		var msg biliMessage
		n, _, _ := biliGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(n) <= 0 {
			break
		}
		biliTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		biliDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
	if w.failure {
		return errBiliWindow
	}
	if w.result != "" {
		return output(biliWindowEvent{Cookie: w.result})
	}
	return nil
}

func showBiliLoginHWND(hwnd uintptr) error {
	biliShowWindow.Call(hwnd, 5) // SW_SHOW
	shown, _, _ := biliIsWindowVisible.Call(hwnd)
	if shown == 0 {
		return errBiliWindow
	}
	return nil
}
