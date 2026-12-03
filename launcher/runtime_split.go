//go:build split_runtime

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

var requiredRuntime = []string{
	"server.jar",
	"netease-api.exe",
	"ffmpeg.exe",
	"cloudflared.exe",
	"jre/bin/java.exe",
	"jre/bin/server/jvm.dll",
	"jre/lib/modules",
}

func prepareRuntime(binDir string, _ func(string)) error {
	for _, name := range requiredRuntime {
		info, err := os.Stat(filepath.Join(binDir, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("配套组件缺失或不完整：bin/%s。请退出 ListenTogether，完整解压新版 ZIP，保留 ListenTogether.exe 旁的 bin 文件夹", name)
		}
	}
	return nil
}
