package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(code int, body, contentRange string) *http.Response {
	return &http.Response{StatusCode: code, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{"Content-Range": {contentRange}}}
}

func outputFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "partial-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestRanges(t *testing.T) {
	m := manifest{Parts: map[string][2]int64{"a": {12, 2}, "b": {10, 5}, "c": {24, 2}, "d": {2000000, 1}, "e": {sourceSize - 5, 6}}}
	got, err := ranges(m, []string{"d", "a", "b", "c"})
	if err != nil || !reflect.DeepEqual(got, []span{{10, 26}, {2000000, 2000001}}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"e", "unknown"} {
		if _, err := ranges(m, []string{bad}); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestDownloadResumes(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != sourceURL || r.Header.Get("Accept-Encoding") != "identity" {
			t.Fatal(r)
		}
		switch r.Header.Get("Range") {
		case "bytes=5-8":
			res := response(206, "ab", fmt.Sprintf("bytes 5-8/%d", sourceSize))
			res.ContentLength = 4
			return res, nil
		case "bytes=7-8":
			return response(206, "cd", fmt.Sprintf("bytes 7-8/%d", sourceSize)), nil
		case "bytes=15-16":
			return response(206, "ef", fmt.Sprintf("bytes 15-16/%d", sourceSize)), nil
		}
		return nil, errors.New("wrong range")
	})}
	dst := outputFile(t)
	if err := download(client, dst, []span{{5, 9}, {15, 17}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst.Name())
	if err != nil || calls != 3 || len(b) != 17 || string(b[5:9]) != "abcd" || string(b[15:]) != "ef" {
		t.Fatal(b, err, calls)
	}
}

func TestDownloadRefusesBadResponses(t *testing.T) {
	valid := fmt.Sprintf("bytes 1-4/%d", sourceSize)
	for name, res := range map[string]*http.Response{
		"unexpected status":             response(429, "", ""),
		"wrong start":                   response(206, "abcd", fmt.Sprintf("bytes 2-5/%d", sourceSize)),
		"wrong total":                   response(206, "abcd", "bytes 1-4/14"),
		"missing range":                 response(206, "abcd", ""),
		"long body":                     response(206, "abcde", valid),
		"empty body":                    response(206, "", valid),
		"partial disguised as complete": response(200, "abcd", ""),
	} {
		t.Run(name, func(t *testing.T) {
			c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) { return res, nil })}
			if download(c, outputFile(t), []span{{1, 5}}) == nil {
				t.Fatal("accepted invalid upstream response")
			}
		})
	}
}

func TestIgnoredRangeUsesVerifiedLocalFixture(t *testing.T) {
	fixture := os.Getenv("LISTENTOGETHER_QA_UPSTREAM")
	if fixture == "" {
		t.Skip("set LISTENTOGETHER_QA_UPSTREAM to MusicParty v1.3.9")
	}
	if !filepath.IsAbs(fixture) || !verifyFile(fixture, sourceSHA) {
		t.Fatal("unverified test input")
	}
	calls := 0
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		f, err := os.Open(fixture)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, ContentLength: sourceSize, Body: f}, nil
	})}
	dst := outputFile(t)
	if err := download(c, dst, []span{{1, 5}, {30, 40}}); err != nil || calls != 1 || !verifyFile(dst.Name(), sourceSHA) {
		t.Fatal(calls, err)
	}
}
