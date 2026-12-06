// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package web serves a library: the feeds and files a podcast client
// subscribes to, and pages to browse, play and read it in a browser.
//
// Nothing is written to disk. A feed is rendered when it is asked for and
// kept in memory until a file of its show changes, so a client polling an
// unchanged show costs a directory listing and gets "not modified".
package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/library"
	"github.com/assanoff/cmd/fm/internal/search"
)

//go:embed static
var staticFS embed.FS

// Options configures a server.
type Options struct {
	// Prefix is the path the shows' feeds and files hang under.
	Prefix string
	// BaseURL is the canonical address: what episode GUIDs are built on,
	// and the feed address offered for copying when the page itself was
	// opened on this machine, where localhost would be no use to a phone.
	BaseURL string
	// Log reports each request; nil keeps quiet.
	Log func(format string, args ...any)
	// Search finds where something was said; nil leaves the pages without a
	// search box.
	Search Searcher
}

// Searcher finds the places a query was said in the library, best first.
type Searcher interface {
	Find(ctx context.Context, q string) ([]search.Hit, error)
}

// Server is the HTTP side of a library.
type Server struct {
	lib   *library.Library
	opt   Options
	pages map[string]*pageTemplate
	mux   *http.ServeMux

	mu    sync.Mutex
	cache map[cacheKey]rendered
}

// cacheKey names one rendered document: a feed or an episode's chapters,
// for one address it was asked at.
type cacheKey struct {
	kind, show, episode, base string
}

type rendered struct {
	sig  uint64
	body []byte
	etag string
}

// New returns the server of a library.
func New(lib *library.Library, opt Options) (*Server, error) {
	pages, err := loadPages()
	if err != nil {
		return nil, err
	}
	s := &Server{
		lib:   lib,
		opt:   opt,
		pages: pages,
		mux:   http.NewServeMux(),
		cache: map[cacheKey]rendered{},
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	p := opt.Prefix
	s.mux.HandleFunc("GET /{$}", s.index)
	s.mux.HandleFunc("GET /s/{show}", s.show)
	s.mux.HandleFunc("GET /s/{show}/{episode}", s.episode)
	s.mux.HandleFunc("GET /search", s.search)
	s.mux.Handle("GET /static/{file}",
		http.StripPrefix("/static/", staticHandler(static)))
	s.mux.HandleFunc("GET "+p+"/{show}/feed.xml", s.feed)
	s.mux.HandleFunc("GET "+p+"/{show}/{file}", s.file)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.opt.Log == nil {
		s.mux.ServeHTTP(w, r)
		return
	}
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	start := time.Now()
	s.mux.ServeHTTP(rec, r)
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	s.opt.Log("%d %s %s from %s in %v", rec.status, r.Method, r.URL.Path, host,
		time.Since(start).Round(time.Millisecond))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// links is where URLs point for this request: the address it came in at, so
// a feed fetched over the network, a tunnel or a domain links back the same
// way, and the canonical address for GUIDs, which must never vary.
func (s *Server) links(r *http.Request) feed.Links {
	return feed.Links{
		Base:     requestBase(r),
		GUIDBase: s.opt.BaseURL,
		Prefix:   s.opt.Prefix,
	}
}

// pageLinks makes the URLs of a page relative to its host, so the pages
// work at whatever address they were opened.
func (s *Server) pageLinks() feed.Links {
	return feed.Links{GUIDBase: s.opt.BaseURL, Prefix: s.opt.Prefix}
}

// shareBase is the address a feed is offered for copying at. Opened on this
// machine, the page's own host is localhost, which is no use on a phone.
func (s *Server) shareBase(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return s.opt.BaseURL
	}
	return requestBase(r)
}

func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := firstValue(r.Header.Get("X-Forwarded-Proto")); p != "" {
		scheme = p
	}
	host := cmp.Or(firstValue(r.Header.Get("X-Forwarded-Host")), r.Host)
	return scheme + "://" + host
}

func firstValue(h string) string {
	v, _, _ := strings.Cut(h, ",")
	return strings.TrimSpace(v)
}

// feed answers a show's RSS.
func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	show, ok := s.lookup(w, r)
	if !ok {
		return
	}
	l := s.links(r)
	doc, err := s.render(cacheKey{"rss", show.Name, "", l.Base}, show.Sig,
		func() ([]byte, error) { return feed.RSS(show, l) })
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveDoc(w, r, "application/rss+xml; charset=utf-8", show.Updated, doc)
}

// file answers anything inside a show: the audio, art and transcripts as
// they lie on disk, and the chapters documents, which are rendered.
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	show, ok := s.lookup(w, r)
	if !ok {
		return
	}
	name := r.PathValue("file")
	if base, ok := strings.CutSuffix(name, ".chapters.json"); ok {
		s.chapters(w, r, show, base)
		return
	}
	if !servable(name) {
		http.NotFound(w, r)
		return
	}
	// os.Root refuses any name that would leave the show's directory, links
	// included, whatever the checks above missed.
	root, err := os.OpenRoot(show.Dir)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if t := contentType(name); t != "" {
		w.Header().Set("Content-Type", t)
	}
	if r.URL.Query().Has("v") {
		// A versioned URL names one state of the file: it can be kept.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	// ServeContent answers range requests, which is what lets a client seek
	// inside an episode instead of downloading it whole.
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) chapters(w http.ResponseWriter, r *http.Request,
	show *library.Show, base string,
) {
	ep, err := show.Episode(base)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	l := s.links(r)
	doc, err := s.render(cacheKey{"chapters", show.Name, base, l.Base}, show.Sig,
		func() ([]byte, error) { return feed.Chapters(show, ep, l) })
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveDoc(w, r, "application/json+chapters; charset=utf-8", show.Updated, doc)
}

// render returns a document from the cache while its show is unchanged, and
// renders it otherwise.
func (s *Server) render(key cacheKey, sig uint64,
	build func() ([]byte, error),
) (rendered, error) {
	s.mu.Lock()
	doc, ok := s.cache[key]
	s.mu.Unlock()
	if ok && doc.sig == sig {
		return doc, nil
	}
	body, err := build()
	if err != nil {
		return rendered{}, err
	}
	sum := sha256.Sum256(body)
	doc = rendered{sig: sig, body: body, etag: `"` + hex.EncodeToString(sum[:12]) + `"`}
	s.mu.Lock()
	s.cache[key] = doc
	s.mu.Unlock()
	return doc, nil
}

// serveDoc answers with a rendered document. With the ETag set,
// ServeContent answers a client that already has it with 304 and no body.
func serveDoc(w http.ResponseWriter, r *http.Request, ctype string,
	mod time.Time, doc rendered,
) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("ETag", doc.etag)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", mod, bytes.NewReader(doc.body))
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) (*library.Show, bool) {
	show, err := s.lib.Show(r.PathValue("show"))
	if errors.Is(err, library.ErrNotFound) {
		s.notFound(w, r)
		return nil, false
	}
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	return show, true
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if s.opt.Log != nil {
		s.opt.Log("%s: %v", r.URL.Path, err)
	}
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// servable is a file name the server hands out: one path segment, not
// hidden, and not one of the files fm reads to know what to do with a show.
func servable(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, `/\:`) && filepath.Base(name) == name &&
		!strings.EqualFold(name, library.ShowConfig) &&
		!strings.EqualFold(name, library.HearList)
}

// contentType names what Go's tables get wrong or do not know: a client
// wants audio/mpeg to play an episode, and the transcripts as text.
func contentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".vtt":
		return "text/vtt; charset=utf-8"
	case ".srt":
		return "application/x-subrip; charset=utf-8"
	case ".md":
		return "text/markdown; charset=utf-8"
	case ".txt", ".pl":
		return "text/plain; charset=utf-8"
	}
	return ""
}

func staticHandler(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The pages ask for these with the binary's version in the URL.
		w.Header().Set("Cache-Control", "public, max-age=3600")
		// Go's own table has no fonts, and the system's may not either.
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Content-Type", "font/woff2")
		}
		files.ServeHTTP(w, r)
	})
}

// Feeds lists a feed address per show, as a client should subscribe to it.
func (s *Server) Feeds() ([]string, error) {
	shows, err := s.lib.Shows()
	if err != nil {
		return nil, err
	}
	l := feed.Links{Base: s.opt.BaseURL, Prefix: s.opt.Prefix}
	out := make([]string, len(shows))
	for i, sh := range shows {
		out[i] = l.FeedURL(sh)
	}
	return out, nil
}

// String names the server in a log line.
func (s *Server) String() string {
	return fmt.Sprintf("fm serving %s", s.lib.Root())
}
