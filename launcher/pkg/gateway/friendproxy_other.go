//go:build !windows

package gateway

import "net/url"

func systemFriendProxy(string) (*url.URL, error) { return nil, nil }
