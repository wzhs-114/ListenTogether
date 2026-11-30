package gateway

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

var errFriendProxy = errors.New("无法使用系统代理连接朋友房间，请检查 Windows 手动代理设置，或用浏览器打开邀请链接")

// FriendProxy chooses a route for a newly opened friend room. Never give the
// resolver a pairing ticket, path or query. Local services and LAN IPs stay local.
func FriendProxy(target *url.URL) (*url.URL, error) {
	host := strings.ToLower(strings.TrimSuffix(target.Hostname(), "."))
	ip := net.ParseIP(strings.SplitN(host, "%", 2)[0])
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return nil, nil
	}
	return systemFriendProxy((&url.URL{Scheme: target.Scheme, Host: target.Host}).String())
}
