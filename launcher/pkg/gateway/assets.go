package gateway

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// jarStaticPrefix is where Spring Boot packages the built web UI.
const jarStaticPrefix = "BOOT-INF/classes/static/"

// Asset size guards. The launcher reads its own signed-in-tree component; the
// limits only protect against a damaged or unexpected archive.
const (
	maxAssetBytes  = 32 << 20
	maxAssetsTotal = 96 << 20
)

type asset struct {
	data        []byte
	contentType string
}

// Assets is the trusted local web UI, loaded once from the local server.jar.
// The gateway never fetches HTML, JavaScript or CSS from the remote room.
type Assets struct {
	files map[string]asset
	index *asset
}

// NewAssets builds an in-memory asset set. Names are relative to the static
// root ("index.html", "assets/app.js"). Intended for tests and for callers that
// already hold the bytes.
func NewAssets(files map[string][]byte) *Assets {
	copied := make(map[string]asset, len(files))
	for name, data := range files {
		name = strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")), "/")
		if name == "" || strings.Contains(name, "..") {
			continue
		}
		copied[name] = asset{data: data, contentType: assetContentType(name)}
	}
	a := &Assets{files: copied}
	if index, ok := copied["index.html"]; ok {
		a.index = &index
	}
	return a
}

// LoadJar reads BOOT-INF/classes/static/ from the local Spring Boot JAR once.
func LoadJar(jarPath string) (*Assets, error) {
	reader, err := zip.OpenReader(jarPath)
	if err != nil {
		return nil, fmt.Errorf("无法读取本机网页组件")
	}
	defer reader.Close()
	files := make(map[string][]byte)
	var total int64
	for _, entry := range reader.File {
		if !strings.HasPrefix(entry.Name, jarStaticPrefix) {
			continue
		}
		name := strings.TrimPrefix(entry.Name, jarStaticPrefix)
		if name == "" || strings.HasSuffix(name, "/") || strings.Contains(name, "..") {
			continue
		}
		if entry.UncompressedSize64 > maxAssetBytes {
			return nil, fmt.Errorf("本机网页组件异常")
		}
		rc, openErr := entry.Open()
		if openErr != nil {
			return nil, fmt.Errorf("本机网页组件无法读取")
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxAssetBytes))
		rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("本机网页组件无法读取")
		}
		if len(data) == 0 {
			continue
		}
		total += int64(len(data))
		if total > maxAssetsTotal {
			return nil, fmt.Errorf("本机网页组件过大")
		}
		files[name] = data
	}
	if len(files) == 0 || files["index.html"] == nil {
		return nil, fmt.Errorf("本机网页组件缺少页面，请重新解压整合包")
	}
	return NewAssets(files), nil
}

// Empty reports whether the asset set can serve anything.
func (a *Assets) Empty() bool { return a == nil || len(a.files) == 0 || a.index == nil }

func assetContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	case ".txt":
		return "text/plain; charset=utf-8"
	default:
		if guessed := mime.TypeByExtension(path.Ext(name)); guessed != "" {
			return guessed
		}
		return "application/octet-stream"
	}
}

// ServeHTTP serves the trusted UI. Unknown extension-less paths fall back to
// index.html so the single-page app can route them.
func (a *Assets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.serve(w, r, "")
}

func (a *Assets) serve(w http.ResponseWriter, r *http.Request, entry string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Empty() {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	file, ok := a.files[name]
	if !ok && path.Ext(name) == "" {
		file, ok = *a.index, true
		name = "index.html"
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	// Use a response-local copy. Different gateways can share the same assets.
	if name == "index.html" && (entry == "local" || entry == "remote") {
		file.data = bytes.Replace(file.data, []byte(`data-room-entry="direct"`),
			[]byte(`data-room-entry="`+entry+`"`), 1)
	}
	w.Header().Set("Content-Type", file.contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(file.data))
}
