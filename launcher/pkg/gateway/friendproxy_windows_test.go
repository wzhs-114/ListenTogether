package gateway

import (
	"net/url"
	"testing"
)

func TestResolvedManualProxy(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"127.0.0.1:9123", "http://127.0.0.1:9123"},
		{"127.0.0.1:9123;other.invalid:99", "http://127.0.0.1:9123"},
		{"https://[::1]:9443", "https://[::1]:9443"},
		{"http://name:fixture@localhost:99", ""},
		{"ftp://localhost:81", ""},
		{"", ""},
	} {
		v, e := parseResolvedProxy(tc.raw)
		if tc.want == "" {
			if e == nil || e.Error() != errFriendProxy.Error() {
				t.Fatal("invalid proxy not safely rejected")
			}
		} else if e != nil || v.String() != tc.want {
			t.Fatal("incorrect resolved proxy")
		}
	}
	for _, raw := range []string{"https://localhost.", "http://127.31.2.8", "http://[::1]", "https://192.168.1.1", "http://[fe80::1%25Ethernet]"} {
		u, _ := url.Parse(raw)
		p, e := FriendProxy(u)
		if e != nil || p != nil {
			t.Fatal("private room should remain direct")
		}
	}
}
