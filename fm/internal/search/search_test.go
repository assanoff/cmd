// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package search

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for seek when FM_FAKE_SEEK says how to behave:
// "answer" answers every query with the paths in FM_FAKE_PATHS, quoting its
// own process id; "die" says something on standard error and exits.
func TestMain(m *testing.M) {
	switch os.Getenv("FM_FAKE_SEEK") {
	case "":
		os.Exit(m.Run())
	case "die":
		fmt.Fprintln(os.Stderr, "seek find: index is broken")
		os.Exit(1)
	default:
		fakeSeek()
		os.Exit(0)
	}
}

func fakeSeek() {
	paths := strings.Split(os.Getenv("FM_FAKE_PATHS"), ",")
	sc := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		res := result{Query: sc.Text()}
		for _, p := range paths {
			res.Hits = append(res.Hits, hit{Path: p, AtMs: 1500, Quote: fmt.Sprint(os.Getpid())})
		}
		_ = enc.Encode(res)
	}
}

func client(t *testing.T, mode, paths, index, lib string) *Client {
	t.Helper()
	t.Setenv("FM_FAKE_SEEK", mode)
	t.Setenv("FM_FAKE_PATHS", paths)
	c := &Client{bin: os.Args[0], lib: lib, index: index}
	t.Cleanup(c.Close)
	return c
}

func TestFindPlacesHits(t *testing.T) {
	index := t.TempDir()
	lib := filepath.Join(index, "radio")
	c := client(t, "answer", strings.Join([]string{
		"radio/vc/Wild Style.mp3",
		"podcasts/talk.mp3",     // outside the library
		"radio/vc/Wild.wav",     // not an episode fm serves
		"radio/vc/old/gone.mp3", // deeper than a show
	}, ","), index, lib)

	hits, err := c.Find(context.Background(), "  про\nналоги ")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("got %+v, want the one episode of the library", hits)
	}
	h := hits[0]
	if h.Show != "vc" || h.Episode != "Wild Style" || h.At != 1500*time.Millisecond {
		t.Errorf("got %+v, want vc / Wild Style at 1.5s", h)
	}
}

// A library that is a single show holds its episodes at its root.
func TestFindInOneShow(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "Wildstyle")
	c := client(t, "answer", "Wild Style.mp3", lib, lib)
	hits, err := c.Find(context.Background(), "rap")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Show != "Wildstyle" || hits[0].Episode != "Wild Style" {
		t.Errorf("got %+v, want the show named after the root", hits)
	}
}

func TestFindKeepsOneSeek(t *testing.T) {
	dir := t.TempDir()
	c := client(t, "answer", "a.mp3", dir, dir)
	first, err := c.Find(context.Background(), "one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Find(context.Background(), "two")
	if err != nil {
		t.Fatal(err)
	}
	if first[0].Quote != second[0].Quote {
		t.Errorf("seek %s answered the first search and %s the second, want one seek",
			first[0].Quote, second[0].Quote)
	}
}

// A seek that fails is reported with what it said, and the next search
// starts another.
func TestFindRestartsAfterFailure(t *testing.T) {
	dir := t.TempDir()
	c := client(t, "die", "a.mp3", dir, dir)
	_, err := c.Find(context.Background(), "one")
	if err == nil || !strings.Contains(err.Error(), "index is broken") {
		t.Fatalf("got %v, want seek's own message", err)
	}

	t.Setenv("FM_FAKE_SEEK", "answer")
	hits, err := c.Find(context.Background(), "two")
	if err != nil || len(hits) != 1 {
		t.Errorf("after a failure: got %+v, %v; want a new seek to answer", hits, err)
	}
}

func TestFindIgnoresBlank(t *testing.T) {
	c := &Client{} // no seek: a blank query never reaches it
	if hits, err := c.Find(context.Background(), " \n "); hits != nil || err != nil {
		t.Errorf("got %v, %v; want nothing", hits, err)
	}
}

func TestFindIndex(t *testing.T) {
	root := t.TempDir()
	lib := filepath.Join(root, "radio", "vc")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := findIndex(lib); ok {
		t.Fatal("found an index where there is none")
	}
	if err := os.MkdirAll(filepath.Join(root, ".seek"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".seek", "index.db"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := findIndex(lib); !ok || got != root {
		t.Errorf("findIndex = %q, %v; want %q, the directory above", got, ok, root)
	}
}
