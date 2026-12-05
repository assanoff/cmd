// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/assanoff/cmd/seek/internal/index"
)

// The JSON shapes are seek's interface for whatever is built on it — a page,
// a player, another program — and every way of asking returns the same ones:
// seek find --format json, a query a line on find's standard input, and seek
// serve over HTTP. The field names are what callers parse, so they must not
// drift when the index changes its structs.
//
// Every path is relative to the root of the index, with forward slashes; the
// caller knows where the root is, and the index stays valid when the tree
// moves.

// result answers one query. hits is never null: nothing found is an empty
// list.
type result struct {
	Query string `json:"query"`
	Hits  []hit  `json:"hits"`
}

// hit is one place a query was found. at is the moment to play from and quote
// what is said there; start_ms, end_ms and text are the whole passage it was
// found in. similarity is the cosine similarity of the query and the quote,
// 0 when the search had no vector; score orders the hits and means nothing
// else.
type hit struct {
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	At         string  `json:"at"`
	AtMs       int64   `json:"at_ms"`
	Quote      string  `json:"quote"`
	StartMs    int64   `json:"start_ms"`
	EndMs      int64   `json:"end_ms"`
	Text       string  `json:"text"`
	Similarity float64 `json:"similarity"`
	Score      float64 `json:"score"`
}

// file is one indexed file. missing is true when the media is no longer on
// disk: the index still finds it, but nothing can play it.
type file struct {
	Path       string `json:"path"`
	Title      string `json:"title"`
	Transcript string `json:"transcript"`
	Duration   string `json:"duration"`
	DurationMs int64  `json:"duration_ms"`
	Passages   int    `json:"passages"`
	Indexed    string `json:"indexed"`
	Missing    bool   `json:"missing"`
}

// transcript is the whole of what the index holds for one file.
type transcript struct {
	Path     string    `json:"path"`
	Segments []segment `json:"segments"`
}

type segment struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

// info describes an index. model is "" for an index of words alone.
type info struct {
	Root  string `json:"root"`
	Model string `json:"model"`
	Files int    `json:"files"`
}

func toResult(q string, hs []index.Hit) result {
	r := result{Query: q, Hits: make([]hit, 0, len(hs))}
	for _, h := range hs {
		r.Hits = append(r.Hits, hit{
			Path:       h.Path,
			Title:      h.Title,
			At:         clock(h.At),
			AtMs:       h.At.Milliseconds(),
			Quote:      h.Quote,
			StartMs:    h.Start.Milliseconds(),
			EndMs:      h.End.Milliseconds(),
			Text:       h.Text,
			Similarity: h.Similarity,
			Score:      h.Score,
		})
	}
	return r
}

func toFile(root string, m index.Media) file {
	_, err := os.Stat(abs(root, m.Path))
	return file{
		Path:       m.Path,
		Title:      m.Title,
		Transcript: m.Transcript,
		Duration:   clock(m.Duration),
		DurationMs: m.Duration.Milliseconds(),
		Passages:   m.Chunks,
		Indexed:    m.Indexed.UTC().Format(time.RFC3339),
		Missing:    errors.Is(err, os.ErrNotExist),
	}
}

func toTranscript(p string, segs []index.Segment) transcript {
	t := transcript{Path: p, Segments: make([]segment, 0, len(segs))}
	for _, s := range segs {
		t.Segments = append(t.Segments, segment{
			StartMs: s.Start.Milliseconds(),
			EndMs:   s.End.Milliseconds(),
			Text:    s.Text,
		})
	}
	return t
}

// clock writes a moment the way chapter lists do: 0:12:34.
func clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// title is what a file is called before anyone names it: its base name.
func title(rel string) string {
	base := path.Base(rel)
	return strings.TrimSuffix(base, path.Ext(base))
}

// searcher answers queries against one index. It starts the embedder the
// first time a query needs a vector and keeps it for the next, so a server or
// a stream of queries pays for the model once.
//
// A search never fails for want of an embedder: without one it searches by
// words, says so once, and goes on that way.
type searcher struct {
	root  string
	idx   *index.Index
	quiet bool

	mu     sync.Mutex
	emb    *embedder
	failed bool // the embedder would not start, or died: words from now on
}

func (s *searcher) find(ctx context.Context, q string, limit int) ([]index.Hit, error) {
	model, _, err := s.idx.Model(ctx)
	if err != nil {
		return nil, err
	}
	var vec []float32
	if model != "" {
		vec = s.vector(ctx, model, q)
	}
	return s.idx.Search(ctx, vec, q, limit)
}

// vector embeds a query with the model the index was built with, or returns
// nil to search by words alone.
func (s *searcher) vector(ctx context.Context, model, q string) []float32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return nil
	}
	// An index rebuilt with another model while a server kept running.
	if s.emb != nil && s.emb.model != model {
		_ = s.emb.close()
		s.emb = nil
	}
	if s.emb == nil {
		e, err := startEmbedder(ctx, embedCommand(), model, true, s.quiet)
		if err != nil {
			s.giveUp(err)
			return nil
		}
		s.emb = e
	}
	vecs, err := s.emb.embed([]string{q})
	if err != nil {
		s.giveUp(err)
		return nil
	}
	return vecs[0]
}

func (s *searcher) giveUp(err error) {
	say(s.quiet, "%v; searching by words alone", err)
	if s.emb != nil {
		_ = s.emb.close()
		s.emb = nil
	}
	s.failed = true
}

func (s *searcher) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.emb != nil {
		_ = s.emb.close()
	}
}

// openRoot opens the index of the tree the current directory is in.
func openRoot() (string, *index.Index, error) {
	root, ok := findRoot(".")
	if !ok {
		return "", nil, errNoIndex
	}
	idx, err := index.Open(indexPath(root))
	return root, idx, err
}
