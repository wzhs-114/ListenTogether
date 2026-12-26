package updates

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// Hold a non-writable, non-deletable file handle from final verification
// through process creation. The updater independently verifies the base.
func startVerified(path, hash string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return invalid
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return invalid
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	if got, err := digest(f); err != nil || got != hash {
		return invalid
	}
	cmd := exec.Command(path, "--after-exit", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
