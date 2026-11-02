package gateway

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestTargetKeyNormalizesRoomIdentity(t *testing.T) {
	same := [][2]string{
		{"https://Example.com/room/", "https://example.com:443/room"},
		{"http://example.com/room", "http://example.com:80/room"},
		{"https://example.com", "https://example.com/"},
	}
	for _, pair := range same {
		left, err := url.Parse(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		right, err := url.Parse(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if TargetKey(left) != TargetKey(right) {
			t.Fatalf("normalization mismatch: %q vs %q", TargetKey(left), TargetKey(right))
		}
	}
	different := []string{
		"https://room-one.example",
		"https://room-two.example",
		"https://room-one.example/other",
		"http://room-one.example",
	}
	seen := map[string]bool{}
	for _, raw := range different {
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		key := TargetKey(parsed)
		if key == "" {
			t.Fatalf("empty key for %q", raw)
		}
		if seen[key] {
			t.Fatalf("different rooms share key %q", key)
		}
		seen[key] = true
	}
	if TargetKey(nil) != "" {
		t.Fatal("nil target has a key")
	}
	// Root paths (empty or "/") and ports keep a stable identity.
	for raw, want := range map[string]string{
		"https://abc.trycloudflare.com":  "https://abc.trycloudflare.com",
		"https://abc.trycloudflare.com/": "https://abc.trycloudflare.com",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
		"http://127.0.0.1:8080/":         "http://127.0.0.1:8080",
	} {
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := TargetKey(parsed); got != want {
			t.Fatalf("TargetKey(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPortBookPersistsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "localweb_ports.json")
	book, err := OpenPortBook(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := book.Port("https://room-one.example"); ok {
		t.Fatal("new book already has a mapping")
	}
	if err = book.Remember("https://room-one.example", 43121); err != nil {
		t.Fatal(err)
	}
	if err = book.Remember("https://room-two.example", 43122); err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenPortBook(path)
	if err != nil {
		t.Fatal(err)
	}
	if port, ok := reloaded.Port("https://room-one.example"); !ok || port != 43121 {
		t.Fatalf("mapping lost: %d %v", port, ok)
	}
	if owner, ok := reloaded.PortOwner(43122); !ok || owner != "https://room-two.example" {
		t.Fatalf("owner lost: %q %v", owner, ok)
	}
	if snapshot := reloaded.Snapshot(); len(snapshot) != 2 {
		t.Fatalf("snapshot = %v", snapshot)
	}
}

func TestPortBookCorruptFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "localweb_ports.json")
	if err := os.WriteFile(path, []byte("not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenPortBook(path); err == nil {
		t.Fatal("corrupt port book accepted")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "not-json" {
		t.Fatal("corrupt port book was overwritten")
	}
}

func TestPortBookSkipsInvalidEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "localweb_ports.json")
	content := `{"version":1,"ports":{"https://ok.example":50001,"":50002,"https://bad.example":70000,"https://zero.example":0}}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	book, err := OpenPortBook(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := book.Snapshot()
	if len(snapshot) != 1 || snapshot["https://ok.example"] != 50001 {
		t.Fatalf("invalid entries kept: %v", snapshot)
	}
}
