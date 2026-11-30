//go:build !split_runtime

package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// The upstream single-file build and the existing QR QA runner still bundle
// their runtime. The normal integrated package uses split_runtime instead.
//
//go:embed all:bin
var embeddedBin embed.FS

func prepareRuntime(binDir string, log func(string)) error {
	err := fs.WalkDir(embeddedBin, "bin", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := filepath.Join(filepath.Dir(binDir), path)
		if d.IsDir() {
			return os.MkdirAll(dest, 0755)
		}
		if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
			return nil
		}
		data, err := embeddedBin.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0755); err != nil {
			return err
		}
		log("[SYSTEM] Extracted " + path)
		return nil
	})
	if err != nil {
		log("[ERROR] " + err.Error())
		return fmt.Errorf("配套组件准备失败，请检查目录是否可写")
	}
	return nil
}
