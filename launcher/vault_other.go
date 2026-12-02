//go:build !windows

package main

import "os"

func reparsePoint(st os.FileInfo) bool { return st.Mode()&os.ModeSymlink != 0 }
func localScanRoot(dir string) bool    { return true }
func userScanFolders() []string        { return nil }
