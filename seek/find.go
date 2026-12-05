// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

func findCommand() *command {
	f := newFlags("find")
	var (
		limit  int
		format string
		quiet  bool
	)
	f.intVar(&limit, "L", "limit", "N", 10, "how many places to return")
	f.stringVar(&format, "", "format", "FMT", "text", "text or json")
	f.boolVar(&quiet, "q", "quiet", "report nothing but errors")

	return &command{
		name:  "find",
		usage: "[-L n] [--format fmt] [-q] [query ...]",
		short: "find where something was said",
		flags: f,
		run: func(ctx context.Context, args []string) error {
			if limit < 1 {
				return usagef("-L must be at least 1")
			}
			if format != "text" && format != "json" {
				return usagef("--format %s: want text or json", format)
			}
			q := strings.TrimSpace(strings.Join(args, " "))
			if q == "" && stdinIsTerminal() {
				return usagef("give a query, or pipe queries in, one a line")
			}

			root, idx, err := openRoot()
			if err != nil {
				return err
			}
			defer func() { _ = idx.Close() }()
			s := &searcher{root: root, idx: idx, quiet: quiet}
			defer s.close()

			if q == "" {
				return stream(ctx, s, os.Stdin, stdout, limit)
			}
			hits, err := s.find(ctx, q, limit)
			if err != nil {
				return err
			}
			if format == "json" {
				return json.NewEncoder(stdout).Encode(toResult(q, hits))
			}
			return printHits(stdout, toResult(q, hits))
		},
	}
}

// stream answers a query a line from r with a JSON line each, as soon as it
// is read, until r ends. It is how a program keeps one seek running beside it
// and searches without paying for the model at every query: fm serve does.
//
// The answers are JSON whatever --format says, because a line is the only
// boundary between them. A blank line gets a result with no hits, so the
// answers stay in step with the queries.
func stream(ctx context.Context, s *searcher, r io.Reader, w io.Writer, limit int) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	for sc.Scan() {
		q := strings.TrimSpace(sc.Text())
		res := result{Query: q, Hits: []hit{}}
		if q != "" {
			hits, err := s.find(ctx, q, limit)
			if err != nil {
				return err
			}
			res = toResult(q, hits)
		}
		if err := enc.Encode(res); err != nil {
			return err
		}
		if err := bw.Flush(); err != nil {
			return err
		}
	}
	return sc.Err()
}

// snippetRunes is how much of a quote a line of text output shows. The JSON
// carries all of it.
const snippetRunes = 300

func printHits(w io.Writer, r result) error {
	for _, h := range r.Hits {
		_, err := fmt.Fprintf(w, "%s  %s\n    %s\n\n", h.At, h.Path, snippet(h.Quote, snippetRunes))
		if err != nil {
			return err
		}
	}
	return nil
}

// snippet shortens text to about n runes, at a word boundary.
func snippet(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return cut + " …"
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
