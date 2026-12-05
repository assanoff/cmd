// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func serveRadio(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv(embedEnv, "")
	radio(t)
	if code, _, errs := seek(t, "index", "-r"); code != 0 {
		t.Fatalf("index: %s", errs)
	}
	root, idx, err := openRoot()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	return newAPI(root, idx, &searcher{root: root, idx: idx, quiet: true}, 10, true)
}

func get(t *testing.T, h http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", target, nil)
	req.Host = "localhost:8782"
	for k, v := range header {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAPI(t *testing.T) {
	h := serveRadio(t)

	w := get(t, h, "/find?q="+url.QueryEscape("налоги")+"&limit=1", nil)
	var r result
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || len(r.Hits) != 1 || r.Hits[0].Path != "talk/a.mp3" {
		t.Errorf("/find: %d %s", w.Code, w.Body)
	}

	w = get(t, h, "/files", nil)
	var files []file
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &files) != nil || len(files) != 2 {
		t.Errorf("/files: %d %s", w.Code, w.Body)
	}

	w = get(t, h, "/transcript?path=talk/a.mp3", nil)
	var tr transcript
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tr) != nil || len(tr.Segments) != 2 {
		t.Errorf("/transcript: %d %s", w.Code, w.Body)
	}

	w = get(t, h, "/", nil)
	var in info
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &in) != nil || in.Files != 2 || in.Model != "" {
		t.Errorf("/: %d %s", w.Code, w.Body)
	}

	for target, want := range map[string]int{
		"/find":                     400,
		"/find?q=x&limit=0":         400,
		"/transcript?path=nope.mp3": 404,
	} {
		if w := get(t, h, target, nil); w.Code != want {
			t.Errorf("%s: %d, want %d", target, w.Code, want)
		}
	}
}

// The transcripts stay on this machine: a name that only resolves to it is
// refused, and only a page from this machine may read the answers.
func TestAPIGuard(t *testing.T) {
	h := serveRadio(t)

	if w := get(t, h, "/files", map[string]string{"Host": "evil.example:8782"}); w.Code != 403 {
		t.Errorf("a foreign host: %d, want 403", w.Code)
	}

	w := get(t, h, "/files", map[string]string{"Origin": "http://localhost:8080"})
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:8080" {
		t.Errorf("a page from this machine: allowed origin %q", got)
	}
	w = get(t, h, "/files", map[string]string{"Origin": "https://evil.example"})
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("a page from elsewhere: allowed origin %q, want none", got)
	}
}
