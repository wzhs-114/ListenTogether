package tunnel

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestFastNetworkCheck(t *testing.T) {
	start := time.Now()
	r := runChecks([]probe{
		{"dns", func(context.Context) error { return &net.DNSError{Err: "private-network"} }},
		{"expired", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		{"ok", func(context.Context) error { return nil }},
		{"reset", func(context.Context) error { return errors.New("sensitive failure") }},
	}, 80*time.Millisecond)
	if time.Since(start) > time.Second {
		t.Fatal("did not bound wait")
	}
	for i, want := range []string{"域名解析失败", "超时", "", "连接失败"} {
		if r.Checks[i].Issue != want {
			t.Fatalf("%+v", r)
		}
	}
}
func TestRemoteFailureStages(t *testing.T) {
	for _, tc := range []struct {
		url, ready bool
		want       string
	}{{false, false, "invite"}, {true, false, "edge"}, {true, true, "lost"}} {
		c := New(nil)
		c.state = State{Running: true, Proxy: true}
		c.ready = make(chan struct{})
		if tc.url {
			c.candidate = "example"
		}
		if tc.ready {
			close(c.ready)
		}
		c.exited()
		if s := c.State(); !s.Proxy || s.Stage != tc.want || s.URL != "" {
			t.Fatalf("%+v", s)
		}
	}
}
