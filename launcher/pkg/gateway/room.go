package gateway

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ParseRoomBase validates a room invite link entered by the user.
//
// Only absolute http(s) base URLs are accepted. Credentials in the URL,
// fragments, queries, other schemes and traversal segments are rejected; the
// target path is preserved so a reverse-proxied deployment under a sub-path
// keeps working.
func ParseRoomBase(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("请输入朋友发来的房间邀请链接")
	}
	if len(raw) > 2048 {
		return nil, fmt.Errorf("房间邀请链接过长")
	}
	if strings.ContainsAny(raw, "\r\n\t") {
		return nil, fmt.Errorf("房间邀请链接格式不正确")
	}
	target, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("房间邀请链接格式不正确")
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("房间邀请链接必须以 http:// 或 https:// 开头")
	}
	if target.Host == "" || target.Hostname() == "" {
		return nil, fmt.Errorf("房间邀请链接缺少有效地址")
	}
	if target.User != nil {
		return nil, fmt.Errorf("房间邀请链接不能包含账号信息")
	}
	if target.Fragment != "" || target.RawQuery != "" {
		return nil, fmt.Errorf("房间邀请链接格式不正确")
	}
	if target.Opaque != "" {
		return nil, fmt.Errorf("房间邀请链接格式不正确")
	}
	// A standard invite (https://abc.trycloudflare.com) has an empty path; it
	// is the root and must be accepted. Only non-empty paths are URI-checked.
	if target.Path != "" {
		if _, err := url.ParseRequestURI(target.Path); err != nil {
			return nil, fmt.Errorf("房间邀请链接路径无效")
		}
	}
	target.Path = strings.TrimRight(target.Path, "/")
	for _, segment := range strings.Split(target.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, fmt.Errorf("房间邀请链接路径无效")
		}
	}
	target.RawPath = ""
	return target, nil
}

// TargetKey is the stable identity of a room for the loopback port book.
// Scheme, lower-cased host, non-default port and the base path participate;
// trailing slashes and default ports are normalized so reopening the same room
// always reuses the same origin.
func TargetKey(target *url.URL) string {
	if target == nil {
		return ""
	}
	scheme := strings.ToLower(target.Scheme)
	host := strings.ToLower(target.Hostname())
	if host == "" {
		return ""
	}
	port := target.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	}
	return scheme + "://" + host + strings.TrimRight(target.Path, "/")
}

// ValidateTarget re-checks a parsed target before the gateway starts.
func ValidateTarget(target *url.URL) error {
	if target == nil {
		return fmt.Errorf("房间地址无效")
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("房间地址无效")
	}
	if target.Host == "" || target.Hostname() == "" {
		return fmt.Errorf("房间地址无效")
	}
	if target.User != nil || target.Fragment != "" || target.RawQuery != "" || target.Opaque != "" {
		return fmt.Errorf("房间地址无效")
	}
	return nil
}
