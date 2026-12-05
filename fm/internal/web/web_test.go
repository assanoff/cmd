// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/assanoff/cmd/fm/internal/library"
)

func mp3() []byte {
	f := make([]byte, 417)
	copy(f, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(f, 384)
}

func server(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"vc/Wild Style.mp3":  string(mp3()),
		"vc/Wild Style.pl":   "Wildstyle\n\nHip hop.\n\n1. 0:00:00 A - B\n2. 0:00:05 C - D\n",
		"vc/Wild Style.srt":  "1\n00:00:00,000 --> 00:00:02,000\nhello\n",
		"vc/cover.jpg":       "jpg",
		"vc/.secret":         "x",
		"vc/fm.conf":         "EMAIL=me@example.com\n",
		"vc/fm.hear":         "Wild Style\n",
		"secret.txt":         "outside every show",
		"vc/Wild Style.json": "{}",
	}
	for name, data := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 3, 19, 12, 0, 0, 0, time.UTC)
	_ = os.Chtimes(filepath.Join(root, "vc", "Wild Style.mp3"), day, day)
	lib, err := library.Open(root, library.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(lib, Options{Prefix: "/radio", BaseURL: "http://10.0.0.5:3224"})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func get(t *testing.T, s *Server, path string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "http://phone.lan:3224"+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestFeed(t *testing.T) {
	s, _ := server(t)
	w := get(t, s, "/radio/vc/feed.xml")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/rss+xml") {
		t.Fatalf("feed: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	for _, want := range []string{
		// The GUID is built on the canonical address, whatever the request's.
		`<guid isPermaLink="false">http://10.0.0.5:3224/radio/vc/Wild%20Style</guid>`,
		// Everything a client fetches points where the feed came from.
		`url="http://phone.lan:3224/radio/vc/Wild%20Style.mp3"`,
		`<podcast:chapters type="application/json+chapters" url="http://phone.lan:3224/radio/vc/Wild%20Style.chapters.json">`,
		`<podcast:transcript type="application/x-subrip"`,
		`<pubDate>Thu, 19 Mar 2026 12:00:00 +0000</pubDate>`,
		`<itunes:duration>0:10</itunes:duration>`,
		`<psc:chapter start="5" title="C — D">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("feed lacks %s", want)
		}
	}

	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if again := get(t, s, "/radio/vc/feed.xml"); again.Body.String() != body {
		t.Error("an unchanged show rendered differently")
	}
	if w := get(t, s, "/radio/vc/feed.xml", "If-None-Match", etag); w.Code != http.StatusNotModified {
		t.Errorf("conditional request: %d, want 304", w.Code)
	}
}

func TestChaptersDocument(t *testing.T) {
	s, _ := server(t)
	w := get(t, s, "/radio/vc/Wild%20Style.chapters.json")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"startTime": 5,`) {
		t.Errorf("chapters: %d %s", w.Code, w.Body)
	}
	if w := get(t, s, "/radio/vc/Nope.chapters.json"); w.Code != 404 {
		t.Errorf("chapters of a missing episode: %d", w.Code)
	}
}

func TestFiles(t *testing.T) {
	s, _ := server(t)
	w := get(t, s, "/radio/vc/Wild%20Style.mp3", "Range", "bytes=0-99")
	if w.Code != http.StatusPartialContent || w.Body.Len() != 100 ||
		w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Errorf("range: %d %d %s", w.Code, w.Body.Len(), w.Header().Get("Content-Type"))
	}
	for _, path := range []string{
		"/radio/vc/.secret",
		"/radio/vc/fm.conf",
		"/radio/vc/FM.HEAR",
		"/radio/vc/..%2Fsecret.txt",
		"/radio/vc/..%5Csecret.txt",
		"/radio/vc/missing.mp3",
		"/radio/_x/feed.xml",
		"/radio/../secret.txt",
	} {
		// A path with ".." in it is cleaned by a redirect to a path that
		// is not served either.
		if w := get(t, s, path); w.Code != 404 && w.Code/100 != 3 {
			t.Errorf("%s: %d, want it refused", path, w.Code)
		}
	}
}

func TestPages(t *testing.T) {
	s, _ := server(t)
	for _, c := range []struct{ path, want string }{
		{"/", `href="/s/vc"`},
		{"/", `data-cols-set="3"`},
		{"/s/vc", `value="http://phone.lan:3224/radio/vc/feed.xml"`},
		{"/s/vc", "1 episode ·"},
		{"/s/vc/Wild%20Style", `<p class="cue" data-seek="0" data-end="2">`},
		{"/s/vc/Wild%20Style", `<tr data-seek="5"`},
		// htmx swaps #main; the crumbs above it come along out of band.
		{"/s/vc", `hx-select-oob="#crumbs"`},
		{"/s/vc", `<nav class="crumbs" id="crumbs">`},
		// Back restores the page from htmx's snapshot; the player must not
		// be in it, or a dead copy replaces the one playing.
		{"/s/vc", `<div id="page" hx-history-elt>`},
	} {
		w := get(t, s, c.path)
		if w.Code != 200 || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d, lacks %s", c.path, w.Code, c.want)
		}
	}
	if w := get(t, s, "/s/vc/Nope"); w.Code != 404 {
		t.Errorf("missing episode: %d", w.Code)
	}
	// The font the stylesheet names is there, and is said to be a font.
	w := get(t, s, "/static/openmono-regular-latin.woff2")
	if w.Code != 200 || w.Header().Get("Content-Type") != "font/woff2" {
		t.Errorf("font: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

// A page opened on this machine offers the canonical address for copying:
// localhost would be no use on the phone it is pasted into.
func TestShareAddressFromLocalhost(t *testing.T) {
	s, _ := server(t)
	r := httptest.NewRequest(http.MethodGet, "http://localhost:3224/s/vc", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `value="http://10.0.0.5:3224/radio/vc/feed.xml"`) {
		t.Error("the copy field offers localhost")
	}
}
