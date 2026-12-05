// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/assanoff/cmd/seek/internal/index"
)

func serveCommand() *command {
	f := newFlags("serve")
	var (
		addr, port string
		limit      int
		quiet      bool
	)
	f.stringVar(&addr, "a", "addr", "ADDR", "localhost", "address to listen on")
	f.stringVar(&port, "p", "port", "PORT", "8782", "port to listen on")
	f.intVar(&limit, "L", "limit", "N", 10, "places a search returns when it does not say")
	f.boolVar(&quiet, "q", "quiet", "report nothing but errors")

	return &command{
		name:  "serve",
		usage: "[-a addr] [-p port] [-L n] [-q]",
		short: "answer searches over HTTP, as JSON, for a page or a program",
		flags: f,
		run: func(ctx context.Context, args []string) error {
			if len(args) > 0 {
				return usagef("serve takes no arguments")
			}
			if limit < 1 {
				return usagef("-L must be at least 1")
			}
			root, idx, err := openRoot()
			if err != nil {
				return err
			}
			defer func() { _ = idx.Close() }()
			s := &searcher{root: root, idx: idx, quiet: quiet}
			defer s.close()

			ln, err := net.Listen("tcp", net.JoinHostPort(addr, port))
			if err != nil {
				return err
			}
			srv := &http.Server{
				Handler:           newAPI(root, idx, s, limit, isLoopback(addr)),
				ReadHeaderTimeout: 10 * time.Second,
			}
			// The address goes to standard output, so a program that starts
			// the server can read where it is.
			_, _ = fmt.Fprintf(stdout, "http://%s/\n", ln.Addr())

			errc := make(chan error, 1)
			go func() { errc <- srv.Serve(ln) }()
			select {
			case err := <-errc:
				return err
			case <-ctx.Done():
			}
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return srv.Shutdown(stop)
		},
	}
}

// api answers:
//
//	GET /                    info: the root, the model, how many files
//	GET /find?q=...&limit=n  result: the places, best first
//	GET /files               []file: what is indexed
//	GET /transcript?path=p   transcript: all of one file, as indexed
//
// in the shapes api.go describes, and an error as {"error": "..."} with a 4xx
// or 5xx status.
type api struct {
	root  string
	idx   *index.Index
	s     *searcher
	limit int
}

func newAPI(root string, idx *index.Index, s *searcher, limit int, local bool) http.Handler {
	a := &api{root: root, idx: idx, s: s, limit: limit}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.info)
	mux.HandleFunc("GET /find", a.find)
	mux.HandleFunc("GET /files", a.files)
	mux.HandleFunc("GET /transcript", a.transcript)
	return guard(mux, local)
}

func (a *api) info(w http.ResponseWriter, r *http.Request) {
	model, _, err := a.idx.Model(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ms, err := a.idx.List(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, info{Root: a.root, Model: model, Files: len(ms)})
}

func (a *api) find(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		fail(w, http.StatusBadRequest, errors.New("q is empty"))
		return
	}
	limit := a.limit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			fail(w, http.StatusBadRequest, fmt.Errorf("limit %q: want a number from 1", v))
			return
		}
		limit = n
	}
	hits, err := a.s.find(r.Context(), q, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, toResult(q, hits))
}

func (a *api) files(w http.ResponseWriter, r *http.Request) {
	ms, err := a.idx.List(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]file, 0, len(ms))
	for _, m := range ms {
		out = append(out, toFile(a.root, m))
	}
	reply(w, out)
}

func (a *api) transcript(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	m, ok, err := a.idx.Lookup(r.Context(), p)
	switch {
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	case !ok:
		fail(w, http.StatusNotFound, fmt.Errorf("%q is not in the index", p))
		return
	}
	segs, err := a.idx.Transcript(r.Context(), m.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, toTranscript(m.Path, segs))
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// A failed write leaves nothing to do: the status line is out already.
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// guard keeps the transcripts on this machine.
//
// Served on a loopback address, the API answers only requests that name a
// loopback host: otherwise a page anywhere could reach it through a name that
// resolves to this machine (DNS rebinding). And a page may read the answers
// only if it was itself served from this machine, such as fm serve's: without
// that a site the user visits could read the transcripts of localhost:8782 as
// easily as its own pages.
//
// Served on another address with -a, the address was the choice to share; the
// host check is off then, and the origin check still applies.
func guard(h http.Handler, local bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if local && !isLoopback(hostOnly(r.Host)) {
			fail(w, http.StatusForbidden, errors.New("seek serve answers only to this machine"))
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err == nil && isLoopback(u.Hostname()) {
				w.Header().Set("Access-Control-Allow-Origin", o)
				w.Header().Add("Vary", "Origin")
			}
		}
		h.ServeHTTP(w, r)
	})
}

func hostOnly(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(hostport, "[]")
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
