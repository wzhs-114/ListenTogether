//go:build windows

package main

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func reparsePoint(st os.FileInfo) bool {
	attr, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func localScanRoot(dir string) bool {
	volume := filepath.VolumeName(dir)
	if len(volume) != 2 || volume[1] != ':' {
		return false
	}
	path, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return false
	}
	kind := windows.GetDriveType(path)
	return kind == windows.DRIVE_FIXED || kind == windows.DRIVE_REMOVABLE
}

func userScanFolders() []string {
	var dirs []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Downloads, windows.FOLDERID_Documents} {
		if dir, err := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}
