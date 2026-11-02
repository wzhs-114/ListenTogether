package gateway

import (
	"archive/zip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeJar(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.jar")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, body := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func serve(t *testing.T, assets *Assets, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	assets.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestLoadJarReadsOnlyBundledStatic(t *testing.T) {
	path := writeJar(t, map[string]string{
		"BOOT-INF/classes/static/index.html":    "<html>jar-index</html>",
		"BOOT-INF/classes/static/assets/app.js": "console.log('jar-js')",
		"BOOT-INF/classes/static/vite.svg":      "<svg/>",
		"BOOT-INF/classes/application.yml":      "server: 8080",
		"META-INF/MANIFEST.MF":                  "Implementation-Version: test",
	})
	assets, err := LoadJar(path)
	if err != nil {
		t.Fatal(err)
	}
	recorder := serve(t, assets, http.MethodGet, "http://local/")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "jar-index") {
		t.Fatalf("index = %d %q", recorder.Code, recorder.Body.String())
	}
	recorder = serve(t, assets, http.MethodGet, "http://local/assets/app.js")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("asset = %d %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	// Files outside the static prefix are never served.
	recorder = serve(t, assets, http.MethodGet, "http://local/application.yml")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("non-static jar entry served: %d", recorder.Code)
	}
	recorder = serve(t, assets, http.MethodGet, "http://local/room/deep")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "jar-index") {
		t.Fatalf("SPA fallback = %d", recorder.Code)
	}
}

func TestLoadJarRequiresIndexAndAssets(t *testing.T) {
	path := writeJar(t, map[string]string{
		"BOOT-INF/classes/static/assets/app.js": "console.log('no-index')",
	})
	if _, err := LoadJar(path); err == nil {
		t.Fatal("jar without index.html accepted")
	}
	if _, err := LoadJar(filepath.Join(t.TempDir(), "missing.jar")); err == nil {
		t.Fatal("missing jar accepted")
	}
}

func TestAssetsRejectsOtherMethodsAndUnsafePaths(t *testing.T) {
	assets := NewAssets(map[string][]byte{
		"index.html":     []byte("<html>index</html>"),
		"../evil.txt":    []byte("evil"),
		"/assets/app.js": []byte("js"),
	})
	if recorder := serve(t, assets, http.MethodPost, "http://local/"); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d", recorder.Code)
	}
	if recorder := serve(t, assets, http.MethodGet, "http://local/evil.txt"); recorder.Code != http.StatusNotFound {
		t.Fatalf("traversal entry served: %d", recorder.Code)
	}
	if recorder := serve(t, assets, http.MethodGet, "http://local/assets/app.js"); recorder.Code != http.StatusOK {
		t.Fatalf("normalized asset = %d", recorder.Code)
	}
	if recorder := serve(t, assets, http.MethodGet, "http://local/unknown.bin"); recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown extension = %d", recorder.Code)
	}
}
