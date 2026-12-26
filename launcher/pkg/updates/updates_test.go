package updates

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type fixture func(*http.Request) (*http.Response, error)

func (f fixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSignedUpdates(t *testing.T) {
	for _, tc := range []struct {
		test, version, want string
		download            bool
	}{
		{"notify", "1.10.0", "available", false}, {"ok", "1.10.0", "ready", true},
		{"equal", "1.9.9", "current", true}, {"rollback", "1.8.0", "current", true},
		{"other-base", "1.10.0", "full", true}, {"bad-version", "v123", "", true},
		{"tampered", "1.10.0", "", true}, {"signature", "1.10.0", "", true},
	} {
		t.Run(tc.test, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "ListenTogether.exe")
			os.WriteFile(exe, []byte("installed"), 0600)
			key, priv, _ := ed25519.GenerateKey(rand.Reader)
			data := []byte("fixture never run")
			info := Manifest{tc.version, fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data)), []string{fileHash(exe)}}
			if tc.test == "other-base" {
				info.Bases = []string{"unknown"}
			}
			raw, _ := json.Marshal(info)
			sig := ed25519.Sign(priv, raw)
			if tc.test == "signature" {
				sig[0] ^= 1
			}
			feed, _ := json.Marshal(Signed{raw, sig})
			downloads := 0
			m := Manager{Key: key, Version: "1.9.9", Exe: exe, Client: &http.Client{Transport: fixture(func(r *http.Request) (*http.Response, error) {
				out := feed
				if r.URL.String() != releases+"latest/download/listentogether-update.json" {
					if r.URL.String() != releases+"download/listentogether-v1.10.0/ListenTogether-Update.exe" {
						t.Fatal("unexpected request")
					}
					downloads++
					out = data
					if tc.test == "tampered" {
						out[1] ^= 1
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(out))}, nil
			})}}
			result, err := m.Check(tc.download)
			if (tc.want == "") != (err != nil) || result.Status != tc.want {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if (downloads == 1) != (tc.test == "ok" || tc.test == "tampered") {
				t.Fatal("unexpected download count")
			}
			if (m.pending != "") != (tc.test == "ok") {
				t.Fatal("wrong file staged")
			}
			if tc.test == "ok" {
				os.WriteFile(filepath.Join(dir, pendingName), []byte("replaced"), 0600)
				if m.Finish(true) != invalid {
					t.Fatal("didn't reject modified installer")
				}
			}
			if got, _ := os.ReadFile(exe); string(got) != "installed" {
				t.Fatal("live application changed")
			}
		})
	}
}
