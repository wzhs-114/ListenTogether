//go:build windows

package main

import (
	"net/url"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"launcher/pkg/bililogin"
)

// Win32 WebView2 ABI, checked against Microsoft.Web.WebView2's WebView2.h.
// go-webview2 v1.0.22's edge wrapper does not expose these operations
// (its GetCookies wrongly passes an out-pointer instead of a callback).
const (
	comRelease                   = 2
	controllerClose              = 24
	coreAddNavigationStarting    = 7
	coreRemoveNavigationStarting = 8
	coreAddNewWindowRequested    = 44
	coreRemoveNewWindowRequested = 45
	navStartingGetURI            = 3
	navStartingPutCancel         = 8
	navCompletedGetSuccess       = 3
	newWindowPutHandled          = 6
	cookieManagerGetCookies      = 5
	cookieGetName                = 3
	cookieGetValue               = 4
)

//go:uintptrescapes
func biliCOMCall(object unsafe.Pointer, slot int, args ...uintptr) error {
	vtable := *(**[46]uintptr)(object)
	hr, _, _ := syscall.SyscallN(vtable[slot], append([]uintptr{uintptr(object)}, args...)...)
	if int32(hr) < 0 {
		return windows.Errno(hr)
	}
	return nil
}

type biliCookieCallback func(uintptr, *edge.ICoreWebView2CookieList) uintptr
type biliNavigateCallback func(unsafe.Pointer) uintptr
type biliPopupCallback func(unsafe.Pointer) uintptr

func init() {
	combridge.RegisterVTable[combridge.IUnknown, biliCookieCallback]("{5a4f5069-5c15-47c3-8646-f4de1c116670}",
		func(this, code uintptr, list *edge.ICoreWebView2CookieList) uintptr {
			return combridge.Resolve[biliCookieCallback](this)(code, list)
		})
	combridge.RegisterVTable[combridge.IUnknown, biliNavigateCallback]("{9adbe429-f36d-432b-9ddc-f8881fbd76e3}",
		func(this, _ uintptr, args unsafe.Pointer) uintptr {
			return combridge.Resolve[biliNavigateCallback](this)(args)
		})
	combridge.RegisterVTable[combridge.IUnknown, biliPopupCallback]("{d4c185fe-c81c-4989-97af-2d3fa7ab5651}",
		func(this, _ uintptr, args unsafe.Pointer) uintptr {
			return combridge.Resolve[biliPopupCallback](this)(args)
		})
}

func guardBiliNavigation(core *edge.ICoreWebView2, allowed func(string) bool) (func(), error) {
	browser := unsafe.Pointer(core)
	nav := combridge.New[biliNavigateCallback](biliNavigateCallback(func(args unsafe.Pointer) uintptr {
		if !allowed(webViewString(args, navStartingGetURI)) {
			_ = biliCOMCall(args, navStartingPutCancel, 1)
		}
		return 0
	}))
	pop := combridge.New[biliPopupCallback](biliPopupCallback(func(args unsafe.Pointer) uintptr {
		_ = biliCOMCall(args, newWindowPutHandled, 1)
		return 0
	}))
	var navToken, popupToken uint64
	closeHandlers := func() { pop.Close(); nav.Close() }
	remove := func(slot int, token uint64) {
		if unsafe.Sizeof(uintptr(0)) == 4 {
			_ = biliCOMCall(browser, slot, uintptr(token), uintptr(token>>32))
		} else {
			_ = biliCOMCall(browser, slot, uintptr(token))
		}
	}
	if err := biliCOMCall(browser, coreAddNavigationStarting, nav.Ref(), uintptr(unsafe.Pointer(&navToken))); err != nil {
		closeHandlers()
		return nil, err
	}
	if err := biliCOMCall(browser, coreAddNewWindowRequested, pop.Ref(), uintptr(unsafe.Pointer(&popupToken))); err != nil {
		remove(coreRemoveNavigationStarting, navToken)
		closeHandlers()
		return nil, err
	}
	return func() {
		remove(coreRemoveNewWindowRequested, popupToken)
		remove(coreRemoveNavigationStarting, navToken)
		closeHandlers()
	}, nil
}

func allowedBiliLoginURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	return u.Hostname() == "passport.bilibili.com" || u.Hostname() == "www.bilibili.com"
}

func webViewString(object unsafe.Pointer, slot int) string {
	var value *uint16
	if biliCOMCall(object, slot, uintptr(unsafe.Pointer(&value))) != nil || value == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(value))
	return windows.UTF16PtrToString(value)
}

func readBiliCookies(list *edge.ICoreWebView2CookieList) string {
	count, err := list.GetCount()
	if err != nil {
		return ""
	}
	cookies := make(map[string]string)
	for i := uint32(0); i < count; i++ {
		cookie, err := list.GetItem(i)
		if err != nil || cookie == nil {
			continue
		}
		p := unsafe.Pointer(cookie)
		name := webViewString(p, cookieGetName)
		if bililogin.WantedCookie(name) && cookies[name] == "" {
			cookies[name] = webViewString(p, cookieGetValue)
		}
		cookie.Release()
	}
	return bililogin.Header(cookies)
}
