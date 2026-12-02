package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func killOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil) // private, non-inheritable
	if err != nil {
		return 0, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// No breakaway: FFmpeg and other descendants must die with their service.
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// TerminateTree is the fallback for legacy/unmanaged processes. The caller
// keeps the process handle open throughout, so taskkill cannot hit a reused PID.
func TerminateTree(ctx context.Context, pinned windows.Handle) error {
	status, err := windows.WaitForSingleObject(pinned, 0)
	if err != nil || status == windows.WAIT_OBJECT_0 {
		return err
	}
	pid, err := windows.GetProcessId(pinned)
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	kill := exec.CommandContext(ctx, filepath.Join(system, "taskkill.exe"), "/PID", strconv.FormatUint(uint64(pid), 10), "/T", "/F")
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return kill.Run()
}

// os/exec has no job-list creation attribute. Use CreateProcessW here only
// for managed services, never for launcher windows. Restrict inheritance to
// the three standard streams; in particular the child must NOT inherit job.
func startManaged(ctx context.Context, cmd *exec.Cmd, warn func(error)) (startedChild, error) {
	return startWithJob(ctx, cmd, killOnCloseJob, warn)
}

func startWithJob(ctx context.Context, cmd *exec.Cmd, newJob func() (windows.Handle, error), warn func(error)) (startedChild, error) {
	if cmd.Err != nil {
		return startedChild{}, cmd.Err
	}
	path := cmd.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(cmd.Dir, path)
		var err error
		if path, err = filepath.Abs(path); err != nil {
			return startedChild{}, err
		}
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return startedChild{}, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return startedChild{}, err
		}
	}
	for _, entry := range cmd.Env {
		if strings.ContainsRune(entry, 0) {
			return startedChild{}, errors.New("invalid environment entry")
		}
	}
	var env []uint16
	for _, entry := range cmd.Environ() { // case-insensitive, last setting wins
		s, err := windows.UTF16FromString(entry)
		if err != nil {
			return startedChild{}, err
		}
		env = append(env, s...)
	}
	env = append(env, 0)
	in, err := os.Open(os.DevNull)
	if err != nil {
		return startedChild{}, err
	}
	defer in.Close()
	var streams [3]windows.Handle
	for i, f := range []*os.File{in, cmd.Stdout.(*os.File), cmd.Stderr.(*os.File)} {
		if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(f.Fd()), windows.CurrentProcess(), &streams[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return startedChild{}, err
		}
		defer windows.CloseHandle(streams[i])
	}
	create := func(job windows.Handle, flags uint32) (pi windows.ProcessInformation, err error) {
		attrs, err := windows.NewProcThreadAttributeList(2)
		if err != nil {
			return pi, err
		}
		defer attrs.Delete()
		if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&streams[0]), unsafe.Sizeof(streams)); err != nil {
			return pi, err
		}
		if job != 0 {
			const procThreadAttributeJobList = 0x0002000d
			if err = attrs.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
				return pi, err
			}
		}
		var si windows.StartupInfoEx
		si.Cb = uint32(unsafe.Sizeof(si))
		si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
		si.StdInput, si.StdOutput, si.StdErr = streams[0], streams[1], streams[2]
		si.ProcThreadAttributeList = attrs.List()
		line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
		if err != nil {
			return pi, err
		}
		flags |= windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW
		err = windows.CreateProcess(app, line, nil, nil, true, flags, &env[0], dir, &si.StartupInfo, &pi)
		return pi, err
	}

	job, jobErr := newJob()
	pi, err := create(job, 0)
	if err != nil && job != 0 {
		// Older Windows / restricted outer jobs may reject the atomic job
		// list. Assign before resuming, so no early child can escape.
		pi, err = create(0, windows.CREATE_SUSPENDED)
		if err == nil {
			jobErr = windows.AssignProcessToJobObject(job, pi.Process)
			if _, err = windows.ResumeThread(pi.Thread); err != nil {
				windows.TerminateProcess(pi.Process, 1)
				windows.CloseHandle(pi.Process)
				windows.CloseHandle(pi.Thread)
			}
		}
	}
	if err != nil {
		if job != 0 {
			windows.CloseHandle(job)
		}
		return startedChild{}, err
	}
	windows.CloseHandle(pi.Thread)
	if jobErr != nil {
		if job != 0 {
			windows.CloseHandle(job)
			job = 0
		}
		warn(jobErr)
	}
	stopped := make(chan struct{})
	stopWatch := context.AfterFunc(ctx, func() {
		defer close(stopped)
		if job != 0 && windows.TerminateJobObject(job, 1) == nil {
			return
		}
		timeout, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if TerminateTree(timeout, pi.Process) != nil {
			windows.TerminateProcess(pi.Process, 1)
		}
	})
	return startedChild{pi.ProcessId, func() int {
		_, err := windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		if !stopWatch() {
			<-stopped
		}
		defer windows.CloseHandle(pi.Process)
		if job != 0 {
			windows.CloseHandle(job) // also frees pipes held by surviving descendants
		}
		var code uint32
		if err != nil || windows.GetExitCodeProcess(pi.Process, &code) != nil {
			return -1
		}
		return int(code)
	}}, nil
}
