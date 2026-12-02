package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPrivateJobKillsOnCloseWithoutBreakaway(t *testing.T) {
	job, err := killOnCloseJob()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)), nil); err != nil {
		t.Fatal(err)
	}
	if flags := limits.BasicLimitInformation.LimitFlags; flags != windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE {
		t.Fatalf("unexpected job flags %#x", flags)
	}
}

const helperTest = "-test.run=^TestJobTreeHelper$"

func TestRestrictedJobFallsBackWithoutBlockingStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessHelper$")
	cmd.Stdout, cmd.Stderr = sink, sink
	cmd.Env = append(os.Environ(), "MUSICPARTY_TEST_HELPER=1")
	var warning error
	child, err := startWithJob(ctx, cmd, func() (windows.Handle, error) {
		return 0, windows.ERROR_ACCESS_DENIED
	}, func(err error) { warning = err })
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	code := child.wait()
	if !errors.Is(warning, windows.ERROR_ACCESS_DENIED) || code == 0 {
		t.Fatalf("restricted job: warning=%v, fallback exit=%d", warning, code)
	}
}

func TestJobTreeHelper(t *testing.T) {
	role := os.Getenv("MUSICPARTY_JOB_TEST_ROLE")
	if role == "" {
		return
	}
	dir := os.Getenv("MUSICPARTY_JOB_TEST_DIR")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	switch role {
	case "launcher":
		m := NewServiceManager()
		if err := m.StartProcess("JAVA_SERVER", exe, dir, []string{"MUSICPARTY_JOB_TEST_ROLE=service"}, helperTest); err != nil {
			t.Fatal(err)
		}
		defer m.StopAll()
	case "service":
		// Spawn at the first possible opportunity, like a service spawning
		// FFmpeg. No Go manager or explicit job assignment for the grandchild.
		grand := exec.Command(exe, helperTest)
		grand.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		grand.Env = append(os.Environ(), "MUSICPARTY_JOB_TEST_ROLE=ffmpeg")
		grand.Stdout, grand.Stderr = os.Stdout, os.Stderr
		if err := grand.Start(); err != nil {
			t.Fatal(err)
		}
		defer grand.Process.Kill()
		if err := os.WriteFile(filepath.Join(dir, "tree"), []byte(fmt.Sprintf("%d %d", os.Getpid(), grand.Process.Pid)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(15 * time.Second) // hard upper bound even if the test fails
}

func TestLauncherCrashKillsBoundServiceAndGrandchild(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launcher := exec.Command(exe, helperTest)
	launcher.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	launcher.Env = append(os.Environ(), "MUSICPARTY_JOB_TEST_ROLE=launcher", "MUSICPARTY_JOB_TEST_DIR="+dir)
	if err := launcher.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if launcher.ProcessState == nil {
			launcher.Process.Kill()
			launcher.Wait()
		}
	}()
	var ids []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "tree"))
		if ids = strings.Fields(string(b)); len(ids) == 2 {
			break
		}
	}
	if len(ids) != 2 {
		t.Fatal("managed service did not launch its child")
	}
	var children []windows.Handle
	for _, id := range ids {
		pid, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		defer windows.TerminateProcess(h, 1) // isolated fixture only, even on assertion failure
		if s, err := windows.WaitForSingleObject(h, 0); err != nil || s != uint32(windows.WAIT_TIMEOUT) {
			t.Fatalf("fixture %s was not alive before crash: %d %v", id, s, err)
		}
		children = append(children, h)
	}
	// Kill only the mock launcher, not its tree. Neither cmd.Cancel nor
	// StopAll can run; only the kernel closing its private job can pass this.
	if err := launcher.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	launcher.Wait()
	for i, h := range children {
		if s, err := windows.WaitForSingleObject(h, 2000); err != nil || s != windows.WAIT_OBJECT_0 {
			t.Errorf("PID %s survived launcher termination: %d %v", ids[i], s, err)
		}
	}
}
