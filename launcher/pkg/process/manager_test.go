package process

import (
	"os"
	"testing"
	"time"
)

func TestProcessHelper(t *testing.T) {
	if os.Getenv("MUSICPARTY_TEST_HELPER") != "1" {
		return
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}
func TestFailedProcessIsNeverMarkedRunning(t *testing.T) {
	m := NewServiceManager()
	defer m.StopAll()
	if err := m.StartProcess("bad", "does-not-exist-musicparty.exe", t.TempDir(), nil); err == nil {
		t.Fatal("missing process reported success")
	}
	if m.GetStatuses()["bad"] {
		t.Fatal("missing process marked alive")
	}
}
func TestStopOwnProcessAndCloseLogChannel(t *testing.T) {
	m := NewServiceManager()
	exe, _ := os.Executable()
	if err := m.StartProcess("helper", exe, t.TempDir(), []string{"MUSICPARTY_TEST_HELPER=1"}, "-test.run=^TestProcessHelper$"); err != nil {
		t.Fatal(err)
	}
	if !m.GetStatuses()["helper"] {
		t.Fatal("started process not reported alive")
	}
	m.StopAll()
	m.StopAll()
	if m.GetStatuses()["helper"] {
		t.Fatal("process left running")
	}
	for range m.LogChannel {
	}
}
func TestStopOneProcessKeepsOtherComponent(t *testing.T) {
	m := NewServiceManager()
	defer m.StopAll()
	exe, _ := os.Executable()
	for _, name := range []string{"JAVA_SERVER", "NETEASE_API"} {
		if err := m.StartProcess(name, exe, t.TempDir(), []string{"MUSICPARTY_TEST_HELPER=1"}, "-test.run=^TestProcessHelper$"); err != nil {
			t.Fatal(err)
		}
	}
	m.StopProcess("NETEASE_API")
	s := m.GetStatuses()
	if s["NETEASE_API"] || !s["JAVA_SERVER"] {
		t.Fatalf("wrong rollback: %v", s)
	}
}
