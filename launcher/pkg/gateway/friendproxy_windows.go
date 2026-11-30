package gateway

import (
	"net/url"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winhttp           = windows.NewLazySystemDLL("winhttp.dll")
	openProxySession  = winhttp.NewProc("WinHttpOpen")
	closeProxySession = winhttp.NewProc("WinHttpCloseHandle")
	getProxyForURL    = winhttp.NewProc("WinHttpGetProxyForUrl")
	freeProxyString   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

type autoProxyOptions struct {
	flags, detect            uint32
	configURL                *uint16
	reserved                 uintptr
	reservedFlags, autoLogon uint32
}
type proxyInfo struct {
	access        uint32
	proxy, bypass *uint16
}

// WinHTTP applies the current user's manual settings and bypass rules to THIS
// origin. ALLOW_STATIC does not discover WPAD, execute PAC or fetch the room.
func systemFriendProxy(origin string) (*url.URL, error) {
	const (
		direct          = 1
		named           = 3
		allowStatic     = 0x200
		noProxyDetected = windows.Errno(12180) // ERROR_WINHTTP_AUTODETECTION_FAILED
	)
	raw, err := windows.UTF16PtrFromString(origin)
	if err != nil {
		return nil, errFriendProxy
	}
	session, _, _ := openProxySession.Call(0, direct, 0, 0, 0)
	if session == 0 {
		return nil, errFriendProxy
	}
	defer closeProxySession.Call(session)
	var info proxyInfo
	opts := autoProxyOptions{flags: allowStatic}
	ok, _, e := getProxyForURL.Call(session, uintptr(unsafe.Pointer(raw)), uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		// WinHTTP may report no discovered proxy when none is configured.
		if e == noProxyDetected {
			return nil, nil
		}
		return nil, errFriendProxy
	}
	if info.bypass != nil {
		defer freeProxyString.Call(uintptr(unsafe.Pointer(info.bypass)))
	}
	if info.proxy != nil {
		defer freeProxyString.Call(uintptr(unsafe.Pointer(info.proxy)))
	}
	if info.access == direct {
		return nil, nil
	}
	if info.access != named || info.proxy == nil {
		return nil, errFriendProxy
	}
	return parseResolvedProxy(windows.UTF16PtrToString(info.proxy))
}

// WinHttpGetProxyForUrl resolves scheme and bypass rules. As with WinHTTP,
// use the first proxy from its ordered result; don't silently fall back to direct.
func parseResolvedProxy(raw string) (*url.URL, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ' ' || r == '\t' })
	if len(parts) == 0 {
		return nil, errFriendProxy
	}
	spec := parts[0]
	if !strings.Contains(spec, "://") {
		spec = "http://" + spec
	}
	p, err := url.Parse(spec)
	if err != nil || p.Hostname() == "" || p.User != nil || p.RawQuery != "" || p.Fragment != "" || p.Path != "" && p.Path != "/" || strings.ContainsAny(p.Host, "=,") {
		return nil, errFriendProxy
	}
	switch p.Scheme {
	case "http", "https", "socks5", "socks5h":
		return p, nil
	}
	return nil, errFriendProxy
}
