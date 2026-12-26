package main

import (
	"os"
	"strings"
	"testing"
)

func TestRTSSHintOnlyOnDetectedProcess(t *testing.T) {
	if strings.Contains(crashMessages("启动器", false).WebView2ProcessCrash, "RTSS") ||
		!strings.Contains(crashMessages("播放窗口", true).WebView2ProcessCrash, "msedgewebview2.exe") {
		t.Fatal("incorrect RTSS hint")
	}
}

// Explicit opt-in only. Sends HEAD / and TLS handshakes, never POST /tunnel.
func TestSystemInviteRoute(t *testing.T) {
	if os.Getenv("LT_VERIFY_NETWORK") != "1" {
		t.Skip("external connectivity check")
	}
	report, err := new(App).CheckRemoteNetwork()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range report.Checks {
		t.Logf("route=%s elapsed=%dms issue=%q", c.ID, c.MS, c.Issue)
	}
}
