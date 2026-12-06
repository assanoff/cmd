//go:build eval

// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/assanoff/cmd/seek/internal/index"
)

// TestEval measures the search on a real archive, the one SEEK_EVAL names.
// Each query of testdata/eval.txt is searched for the way seek find does it,
// and what comes back is held against what the query is after:
//
//	make eval SEEK_EVAL=~/Music/gta/radio
//
// It needs an index over that archive and ai embed, and takes some twenty
// seconds, so it runs only under the eval tag. It fails on a broken run
// alone: the numbers are there to compare two versions of the search, and
// the archive they come from keeps growing.
func TestEval(t *testing.T) {
	dir := os.Getenv("SEEK_EVAL")
	if dir == "" {
		t.Skip("SEEK_EVAL names the archive to measure on")
	}
	cases := loadEval(t)
	root, ok := findRoot(dir)
	if !ok {
		t.Fatalf("%s: %v", dir, errNoIndex)
	}
	idx, err := index.Open(indexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()
	s := &searcher{root: root, idx: idx, quiet: true}
	defer s.close()

	var all, en, ru tally
	for _, c := range cases {
		hits, err := s.find(context.Background(), c.query, 10)
		if err != nil {
			t.Fatalf("%s: %v", c.query, err)
		}
		t.Log(all.add(c, hits))
		if russian(c.query) {
			ru.add(c, hits)
		} else {
			en.add(c, hits)
		}
	}
	if s.failed {
		t.Fatal("ai embed did not answer: these would be the numbers of words alone")
	}
	t.Logf("all      %v", all)
	t.Logf("english  %v", en)
	t.Logf("russian  %v", ru)
}

// evalCase is one query of testdata/eval.txt.
type evalCase struct {
	query string
	want  *regexp.Regexp // what a passage answering it says; nil: none does
}

func loadEval(t *testing.T) []evalCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "eval.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []evalCase
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		q, expr, _ := strings.Cut(line, "\t")
		c := evalCase{query: q}
		if expr != "" {
			if c.want, err = regexp.Compile("(?i)" + expr); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		cases = append(cases, c)
	}
	return cases
}

// tally adds up what a run of queries showed.
type tally struct {
	asked, first, answered int // queries the archive answers, and how well
	right, wrong           int // places shown for them that answer and not
	empty, noise           int // queries it does not answer, places shown
}

// add counts one query and returns its line: whether the first place shown
// answers it, and how many places shown do and do not.
func (t *tally) add(c evalCase, hits []index.Hit) string {
	right := 0
	for _, h := range hits {
		if c.want != nil && c.want.MatchString(h.Text) {
			right++
		}
	}
	wrong := len(hits) - right
	if c.want == nil {
		t.empty++
		t.noise += wrong
		return fmt.Sprintf("·  0+%-2d %s", wrong, c.query)
	}
	t.asked++
	t.right += right
	t.wrong += wrong
	if right > 0 {
		t.answered++
	}
	mark := "✗"
	if len(hits) > 0 && c.want.MatchString(hits[0].Text) {
		t.first++
		mark = "✓"
	}
	return fmt.Sprintf("%s %2d+%-2d %s", mark, right, wrong, c.query)
}

func (t tally) String() string {
	return fmt.Sprintf("first %d/%d  answered %d/%d  answers %d  precision %.2f"+
		"  misses/q %.1f  shown for nothing/q %.1f",
		t.first, t.asked, t.answered, t.asked, t.right,
		ratio(t.right, t.right+t.wrong), ratio(t.wrong, t.asked),
		ratio(t.noise, t.empty))
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func russian(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Cyrillic, r)
	})
}
