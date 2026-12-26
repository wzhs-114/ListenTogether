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

type progress struct{ n, total int64 }

func (p *progress) Write(b []byte) (int, error) {
	prev := p.n
	p.n += int64(len(b))
	if prev>>21 != p.n>>21 || p.n == p.total {
		fmt.Printf("\r  已下载 %.1f / %.1f MiB", float64(p.n)/(1<<20), float64(p.total)/(1<<20))
	}
	return len(b), nil
}

func githubClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		host := r.URL.Hostname()
		if r.URL.Scheme != "https" || (host != "github.com" && !strings.HasSuffix(host, ".githubusercontent.com")) || len(via) > 5 {
			return errors.New("unexpected redirect")
		}
		return nil
	}}
}

type span struct{ start, end int64 } // half-open interval in the upstream file

// Coalesce adjacent sections (including duplicated strings inside the image).
// Fetching small gaps saves a round trip per small DLL.
func ranges(m manifest, missing []string) ([]span, error) {
	var parts []span
	for _, name := range missing {
		p := m.Parts[name]
		if p[0] < 0 || p[1] <= 0 || p[0] > sourceSize-p[1] {
			return nil, fmt.Errorf("无效的组件位置：%s", name)
		}
		parts = append(parts, span{p[0], p[0] + p[1]})
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].start < parts[j].start })
	var merged []span
	for _, part := range parts {
		if n := len(merged); n > 0 && part.start-merged[n-1].end <= 1<<20 {
			if part.end > merged[n-1].end {
				merged[n-1].end = part.end
			}
		} else {
			merged = append(merged, part)
		}
	}
	return merged, nil
}

// Only a matching 206 may be placed at an offset. Servers ignoring Range
// return 200: use that same response, but require the full upstream digest.
func download(client *http.Client, dst *os.File, parts []span) error {
	var meter progress
	for _, part := range parts {
		meter.total += part.end - part.start
	}
	fmt.Printf("正在从 GitHub 准备缺少的组件，约 %.1f MiB。\n", float64(meter.total)/(1<<20))
	defer fmt.Println()
	for _, part := range parts {
		for attempt := 0; part.start < part.end; attempt++ {
			req, err := http.NewRequest(http.MethodGet, sourceURL, nil)
			if err != nil {
				return err
			}
			req.Header.Set("Accept-Encoding", "identity")
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", part.start, part.end-1))
			res, err := client.Do(req)
			if err != nil {
				return errors.New("无法连接 GitHub，请检查网络或使用离线方式")
			}
			switch res.StatusCode {
			case http.StatusOK:
				fmt.Println("\n当前网络不支持分段下载，改为校验完整的上游文件。")
				meter = progress{total: sourceSize}
				part = span{0, sourceSize}
			case http.StatusPartialContent:
				want := fmt.Sprintf("bytes %d-%d/%d", part.start, part.end-1, sourceSize)
				if res.Header.Get("Content-Range") != want {
					res.Body.Close()
					return errors.New("上游返回的文件范围不匹配，请使用指定版本的原始文件")
				}
			default:
				res.Body.Close()
				return fmt.Errorf("GitHub 下载失败（HTTP %d）", res.StatusCode)
			}
			length := part.end - part.start
			if res.ContentLength >= 0 && res.ContentLength != length {
				res.Body.Close()
				return errors.New("上游返回的文件长度不匹配")
			}
			writer := io.MultiWriter(io.NewOffsetWriter(dst, part.start), &meter)
			n, copyErr := io.Copy(writer, io.LimitReader(res.Body, length+1))
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				if n != sourceSize || copyErr != nil || !verify(io.NewSectionReader(dst, 0, sourceSize), sourceSHA) {
					return errors.New("上游文件未下完整或校验失败")
				}
				return nil
			}
			if n == length && copyErr == nil {
				break
			}
			if n <= 0 || n >= length || attempt >= 2 {
				return errors.New("文件没有下载完整，请检查网络和磁盘空间")
			}
			part.start += n
			fmt.Println("\n连接中断，正在从断点继续…")
		}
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
	parts, err := ranges(m, missing)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".prepare-")
	if err != nil {
		return errors.New("目录不可写，请先解压到有写入权限的文件夹")
	}
	defer os.RemoveAll(tmp)
	source := filepath.Join(root, "MusicParty.exe")
	_, statErr := os.Stat(source)
	local := !errors.Is(statErr, os.ErrNotExist)
	if !local {
		source = filepath.Join(tmp, "upstream.download")
		out, err := os.Create(source)
		if err != nil {
			return err
		}
		err = download(githubClient(), out, parts)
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
	if local && !verify(f, sourceSHA) {
		return errors.New("上游文件校验失败，请使用指定版本的原始文件")
	}
	fmt.Println("正在逐项校验运行组件…")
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
