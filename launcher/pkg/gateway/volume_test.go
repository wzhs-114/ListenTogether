package gateway

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"launcher/pkg/profile"
)

func TestVolumeEndpointSharesLocalValueAndKeepsNickname(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, profile.Volume)
	volume, err := profile.OpenVolumeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	nickname, err := OpenNicknameStore(filepath.Join(dir, profile.Nickname))
	if err != nil {
		t.Fatal(err)
	}
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		http.Error(w, "unexpected request", http.StatusBadGateway)
	}))
	defer upstream.Close()
	mutate := func(o *Options) { o.Nickname, o.Volume = nickname, volume }
	first := startTestGateway(t, upstream.URL, nil, mutate)
	second := startTestGateway(t, upstream.URL, nil, mutate)
	firstClient, secondClient := pair(t, first), pair(t, second)
	read := func(g *Gateway, client *http.Client) volumeResponse {
		t.Helper()
		var got volumeResponse
		res := do(t, client, http.MethodGet, g.Origin()+VolumePath, "", nil, nil)
		if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response: %s %v", res.Status, res.Header)
		}
		readJSON(t, res, &got)
		return got
	}
	if got := read(first, firstClient); got.HasVolume || got.VolumePreference != nil {
		t.Fatalf("expected empty volume: %+v", got)
	}
	put := func(route, body string) {
		t.Helper()
		res := do(t, firstClient, http.MethodPut, first.Origin()+route, first.Origin(),
			strings.NewReader(body), map[string]string{"Content-Type": "application/json"})
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("PUT %s: %s", route, res.Status)
		}
	}
	put(NicknamePath, `{"nickname":"Alice"}`)
	put(VolumePath, `{"volume":0.2514}`)
	if got := read(second, secondClient); !got.HasVolume || got.VolumePreference == nil || got.Volume != 0.251 || got.LastVolume != 0.251 {
		t.Fatalf("expected rounded shared volume: %+v", got.VolumePreference)
	}
	put(VolumePath, `{"volume":0}`)
	put(NicknamePath, `{"nickname":"Bob"}`)
	put(VolumePath, `{"volume":0.9,"onlyIfEmpty":true}`)
	got := read(second, secondClient)
	reopened, err := profile.OpenVolumeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	stored := reopened.Get()
	if !got.HasVolume || stored == nil || got.Volume != 0 || got.LastVolume != 0.251 ||
		*stored != *got.VolumePreference || nickname.Get() != "Bob" || forwarded.Load() != 0 {
		t.Fatalf("volume collision or forwarding: persisted=%v got=%v forwarded=%d", stored, got.VolumePreference, forwarded.Load())
	}
}

func TestVolumeEndpointValidatesPayloadAndLocalSession(t *testing.T) {
	store, err := profile.OpenVolumeStore("")
	if err != nil {
		t.Fatal(err)
	}
	g := startTestGateway(t, "http://127.0.0.1:1", nil, func(o *Options) { o.Volume = store })
	client := pair(t, g)
	for _, tc := range []struct {
		body, contentType, origin string
		code                      int
	}{
		{`{"volume":-0.001}`, "application/json", g.Origin(), 400},
		{`{"volume":1.001}`, "application/json", g.Origin(), 400},
		{`{"volume":NaN}`, "application/json", g.Origin(), 400},
		{`{"volume":1e999}`, "application/json", g.Origin(), 400},
		{`{"volume":"0.5"}`, "application/json", g.Origin(), 400},
		{`{"volume":null}`, "application/json", g.Origin(), 400},
		{`{"volume":0,"lastVolume":0}`, "application/json", g.Origin(), 400},
		{`{}`, "application/json", g.Origin(), 400},
		{`{"volume":0.5}`, "text/plain", g.Origin(), 415},
		{`{"volume":0.5}`, "application/json", "http://remote.example", 403},
		{`{"volume":0.5}`, "application/json", "", 403},
		{`{"volume":1}`, "application/json", g.Origin(), 200},
	} {
		res := do(t, client, http.MethodPut, g.Origin()+VolumePath, tc.origin,
			strings.NewReader(tc.body), map[string]string{"Content-Type": tc.contentType})
		res.Body.Close()
		if res.StatusCode != tc.code {
			t.Errorf("PUT %s (%s): got %d, want %d", tc.body, tc.origin, res.StatusCode, tc.code)
		}
	}
	res := do(t, newPairClient(true), http.MethodGet, g.Origin()+VolumePath, "", nil, nil)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("anonymous volume response: %s", res.Status)
	}
}
