// Windows portable release helper. Only the launcher and server from the
// verified integrated build are used. Never execute the upstream download.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	sourceURL  = "https://github.com/PluvIIter/MusicParty/releases/download/v1.3.9/MusicParty.exe"
	sourceSHA  = "fb99675ba28806864a4bd30ebd92ce73ccd08dbf5ccdb276772c7dac085c4019"
	sourceSize = 211633152
)

// Set by package-public.py. The runtime index cannot select a different
// set of offsets, hashes or file names after the helper has been built.
var manifestSHA string

type manifest struct {
	Launcher string              `json:"launcher_sha256"`
	Server   string              `json:"backend_sha256"`
	Hashes   map[string]string   `json:"runtime_sha256"`
	Parts    map[string][2]int64 `json:"upstream_sections"`
}

func verify(r io.Reader, hash string) bool {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == hash
}

func verifyFile(name, hash string) bool {
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	return verify(f, hash)
}

type progress struct{ n int64 }

func (p *progress) Write(b []byte) (int, error) {
	prev := p.n
	p.n += int64(len(b))
	if prev>>21 != p.n>>21 {
		fmt.Printf("\r  已下载 %d / 202 MiB", p.n>>20)
	}
	return len(b), nil
}

func download(dst *os.File) error {
	client := http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		host := r.URL.Hostname()
		if r.URL.Scheme != "https" || (host != "github.com" && !strings.HasSuffix(host, ".githubusercontent.com")) || len(via) > 5 {
			return errors.New("unexpected redirect")
		}
		return nil
	}}
	response, err := client.Get(sourceURL)
	if err != nil {
		return errors.New("无法连接 GitHub，请检查网络或使用离线方式")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub 下载失败（HTTP %d）", response.StatusCode)
	}
	n, err := io.Copy(io.MultiWriter(dst, &progress{}), io.LimitReader(response.Body, sourceSize+1))
	fmt.Println()
	if err != nil || n != sourceSize {
		return errors.New("文件没有下载完整，请检查网络和磁盘空间")
	}
	return nil
}

func install(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, "build-manifest.json"))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != manifestSHA {
		return errors.New("找不到匹配的组件清单，请完整解压发行包")
	}
	var m manifest
	if err = json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if !verifyFile(filepath.Join(root, "ListenTogether.exe"), m.Launcher) || !verifyFile(filepath.Join(root, "bin", "server.jar"), m.Server) {
		return errors.New("主程序或后台校验失败，请在新的空文件夹中完整解压发行包")
	}
	var missing []string
	for name, hash := range m.Hashes {
		target := filepath.Join(root, "bin", filepath.FromSlash(name))
		_, err := os.Lstat(target)
		if errors.Is(err, os.ErrNotExist) {
			if _, ok := m.Parts[name]; !ok {
				return fmt.Errorf("发行包缺少 %s，请完整解压", name)
			}
			missing = append(missing, name)
		} else if err != nil || !verifyFile(target, hash) {
			return fmt.Errorf("%s 与本版不匹配，已保留原文件，请在新目录解压", name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	tmp, err := os.MkdirTemp(root, ".prepare-")
	if err != nil {
		return errors.New("目录不可写，请先解压到有写入权限的文件夹")
	}
	defer os.RemoveAll(tmp)
	source := filepath.Join(root, "MusicParty.exe")
	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		fmt.Println("正在从 GitHub 下载上游运行组件，约 202 MiB。")
		source = filepath.Join(tmp, "upstream.download")
		out, err := os.Create(source)
		if err != nil {
			return err
		}
		err = download(out)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	} else {
		fmt.Println("使用同目录的 MusicParty.exe，仅提取组件。")
	}
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	if !verify(f, sourceSHA) {
		return errors.New("上游文件校验失败，请使用指定版本的原始文件")
	}
	fmt.Println("正在验证并准备 Java、FFmpeg 和网易云接口…")
	// Verify everything before installing. Existing files are never replaced.
	for _, name := range missing {
		part := m.Parts[name]
		if !verify(io.NewSectionReader(f, part[0], part[1]), m.Hashes[name]) {
			return fmt.Errorf("校验失败：%s", name)
		}
	}
	for _, name := range missing {
		part := m.Parts[name]
		target := filepath.Join(root, "bin", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		staged := filepath.Join(tmp, "part")
		out, err := os.Create(staged)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.NewSectionReader(f, part[0], part[1]))
		closeErr := out.Close()
		if err != nil || closeErr != nil || !verifyFile(staged, m.Hashes[name]) {
			return fmt.Errorf("无法完整写入 %s，请检查磁盘空间", name)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			return errors.New("目录已有变化，请只运行一个准备工具")
		}
		if err := os.Rename(staged, target); err != nil {
			return err
		}
	}
	return nil
}

func run(only bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root := filepath.Dir(exe)
	fmt.Println("ListenTogether · 一起听    |    首次使用")
	fmt.Println("正在检查安装目录…")
	if err := install(root); err != nil {
		return err
	}
	fmt.Println("准备完成。以后直接打开 ListenTogether.exe 即可。")
	if only {
		return nil
	}
	cmd := exec.Command(filepath.Join(root, "ListenTogether.exe"))
	cmd.Dir = root
	return cmd.Start()
}

func main() {
	only := len(os.Args) == 2 && os.Args[1] == "--prepare-only"
	if err := run(only); err != nil {
		fmt.Println("\n未完成：", err)
		fmt.Println("离线准备：下载以下文件，保留原名 MusicParty.exe 放在本工具旁，再双击本工具。")
		fmt.Println(sourceURL)
		if !only {
			fmt.Println("\n按回车关闭")
			fmt.Scanln()
		}
		os.Exit(1)
	}
}
