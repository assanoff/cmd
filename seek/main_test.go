// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as an embedder, the way ai embed works: lines in,
// a JSON line out each. Its vectors count three words, so "taxes" is near
// "налоги" only through the vector, never through the words.
func TestMain(m *testing.M) {
	if os.Getenv("SEEK_TEST_EMBEDDER") == "1" {
		fakeEmbedder()
		return
	}
	os.Exit(m.Run())
}

var topics = [][]string{
	{"налог", "taxes"},
	{"погод", "weather"},
	{"мор", "sea"},
}

func fakeEmbedder() {
	model := "fake"
	for i, a := range os.Args {
		if a == "-m" && i+1 < len(os.Args) {
			model = os.Args[i+1]
		}
	}
	in := bufio.NewScanner(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	for in.Scan() {
		text := strings.ToLower(in.Text())
		vec := make([]float64, len(topics)+1)
		vec[len(topics)] = 0.05
		for i, words := range topics {
			for _, w := range words {
				vec[i] += float64(strings.Count(text, w))
			}
		}
		var norm float64
		for _, v := range vec {
			norm += v * v
		}
		for i := range vec {
			vec[i] /= math.Sqrt(norm)
		}
		b, _ := json.Marshal(map[string]any{"model": model, "embedding": vec})
		_, _ = out.Write(append(b, '\n'))
		_ = out.Flush()
	}
}

// useFakeEmbedder points SEEK_EMBED at the test binary.
func useFakeEmbedder(t *testing.T) {
	t.Helper()
	t.Setenv("SEEK_TEST_EMBEDDER", "1")
	t.Setenv(embedEnv, os.Args[0])
}

// tree writes files under a fresh directory and makes it the current one. A
// value of "" makes an empty file: media seek never reads.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	return root
}

// srtOf is a transcript with one cue a minute.
func srtOf(lines ...string) string {
	var b strings.Builder
	for i, l := range lines {
		start := time.Duration(i) * time.Minute
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, stampOf(start), stampOf(start+time.Minute), l)
	}
	return b.String()
}

func stampOf(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d,000", s/3600, s/60%60, s%60)
}

// seek runs the program and returns its exit code and output.
func seek(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	stdout, stderr = &out, &errs
	t.Cleanup(func() { stdout, stderr = os.Stdout, os.Stderr })
	code := run(context.Background(), args)
	return code, out.String(), errs.String()
}

func radio(t *testing.T) string {
	return tree(t, map[string]string{
		"talk/a.mp3":  "",
		"talk/a.srt":  srtOf("Сегодня поговорим про налоги", "и о погоде в Москве"),
		"talk/b.mp3":  "",
		"talk/b.srt":  srtOf("Отпуск у моря"),
		"talk/c.mp3":  "",
		"music/d.mp3": "",
	})
}

func findJSON(t *testing.T, args ...string) result {
	t.Helper()
	code, out, errs := seek(t, append([]string{"find", "--format", "json"}, args...)...)
	if code != 0 {
		t.Fatalf("find: exit %d: %s", code, errs)
	}
	var r result
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("find: %v in %q", err, out)
	}
	return r
}

func TestIndexAndFindByWords(t *testing.T) {
	t.Setenv(embedEnv, "")
	root := radio(t)

	code, _, errs := seek(t, "index", "-r")
	if code != 0 {
		t.Fatalf("index: exit %d: %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(root, ".seek", "index.db")); err != nil {
		t.Fatalf("no index at the root: %v", err)
	}
	if !strings.Contains(errs, "2 media file(s) have no transcript") {
		t.Errorf("index did not count the files without a transcript: %s", errs)
	}

	r := findJSON(t, "налогами")
	if len(r.Hits) != 1 || r.Hits[0].Path != "talk/a.mp3" || r.Hits[0].At != "0:00:00" {
		t.Fatalf("hits = %+v, want the first minute of talk/a.mp3", r.Hits)
	}
	if r.Hits[0].Similarity != 0 {
		t.Errorf("similarity %v from an index of words alone", r.Hits[0].Similarity)
	}

	// Below the root, the index is found upwards, and paths stay the root's.
	t.Chdir(filepath.Join(root, "talk"))
	if r := findJSON(t, "моря"); len(r.Hits) != 1 || r.Hits[0].Path != "talk/b.mp3" {
		t.Errorf("from a subdirectory: %+v", r.Hits)
	}
}

func TestIndexSkipsWhatIsUnchanged(t *testing.T) {
	t.Setenv(embedEnv, "")
	root := radio(t)
	seek(t, "index", "-r")

	_, _, errs := seek(t, "index", "-r")
	if !strings.Contains(errs, "2 file(s) indexed and unchanged") {
		t.Errorf("second run: %s", errs)
	}

	// A transcript made again is a file to index again.
	srt := filepath.Join(root, "talk", "b.srt")
	if err := os.WriteFile(srt, []byte(srtOf("Отпуск в горах")), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(srt, later, later); err != nil {
		t.Fatal(err)
	}
	code, out, _ := seek(t, "index", "-r", "-n")
	if code != 0 || !strings.Contains(out, "talk/b.mp3 <- talk/b.srt") || strings.Contains(out, "talk/a.mp3 <-") {
		t.Errorf("plan after a new transcript: %s", out)
	}
	seek(t, "index", "-r")
	if r := findJSON(t, "горах"); len(r.Hits) != 1 {
		t.Errorf("the new transcript is not found: %+v", r.Hits)
	}
}

// With an embedder a query finds what was meant: "taxes" shares no word with
// "налоги", only a vector.
func TestIndexAndFindByMeaning(t *testing.T) {
	useFakeEmbedder(t)
	radio(t)

	if code, _, errs := seek(t, "index", "-r", "-q"); code != 0 {
		t.Fatalf("index: exit %d: %s", code, errs)
	}
	r := findJSON(t, "-q", "taxes")
	if len(r.Hits) == 0 || r.Hits[0].Path != "talk/a.mp3" || r.Hits[0].Similarity < 0.9 {
		t.Fatalf("hits = %+v, want talk/a.mp3 by meaning", r.Hits)
	}

	// The model is the index's from now on, and the embedder is told so.
	code, out, _ := seek(t, "index", "-r", "-n")
	if code != 0 || !strings.Contains(out, "-m fake") {
		t.Errorf("plan of a second run: %s", out)
	}
}

// An index of words alone stays one, embedder or not.
func TestWordsAloneStaysSo(t *testing.T) {
	t.Setenv(embedEnv, "")
	root := radio(t)
	seek(t, "index", "talk/a.mp3")

	useFakeEmbedder(t)
	if code, _, errs := seek(t, "index", "-r", "-q"); code != 0 {
		t.Fatalf("index: exit %d: %s", code, errs)
	}
	code, out, _ := seek(t, "-C", root, "ls", "--format", "json")
	var files []file
	if code != 0 || json.Unmarshal([]byte(out), &files) != nil || len(files) != 2 {
		t.Fatalf("ls: %d %s", code, out)
	}
}

func TestFindStream(t *testing.T) {
	t.Setenv(embedEnv, "")
	radio(t)
	seek(t, "index", "-r")

	root, idx, err := openRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()
	s := &searcher{root: root, idx: idx, quiet: true}

	var out bytes.Buffer
	if err := stream(context.Background(), s, strings.NewReader("налоги\n\nморе\n"), &out, 5); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("%d answers for 3 lines: %q", len(lines), out.String())
	}
	var r result
	if err := json.Unmarshal([]byte(lines[1]), &r); err != nil || r.Hits == nil || len(r.Hits) != 0 {
		t.Errorf("a blank line: %q, %v; want no hits, as a list", lines[1], err)
	}
}

func TestMistakes(t *testing.T) {
	t.Setenv(embedEnv, "")
	root := radio(t)

	if code, _, errs := seek(t, "find", "налоги"); code != exitError || !strings.Contains(errs, "no index") {
		t.Errorf("find with no index: %d %s", code, errs)
	}
	seek(t, "index", "-r")

	for _, args := range [][]string{
		{"find", "налоги", "-L", "5"},    // a flag after an operand
		{"index", filepath.Dir(root)},    // outside the index
		{"find", "--format", "xml", "x"}, // no such format
		{"bogus"},
	} {
		if code, _, _ := seek(t, args...); code != exitUsage {
			t.Errorf("seek %v: exit %d, want %d", args, code, exitUsage)
		}
	}
	if code, _, _ := seek(t, "find", "--", "-налоги"); code != 0 {
		t.Errorf("a query after --: exit %d", code)
	}

	// A file named outright with no transcript is an error, not a count.
	code, _, errs := seek(t, "index", "talk/c.mp3")
	if code != exitError || !strings.Contains(errs, "talk/c.mp3: no transcript") {
		t.Errorf("index of a file with no transcript: %d %s", code, errs)
	}
}

func TestRm(t *testing.T) {
	t.Setenv(embedEnv, "")
	root := radio(t)
	seek(t, "index", "-r")

	t.Chdir(filepath.Join(root, "talk"))
	if code, _, errs := seek(t, "rm", "-q", "a.mp3"); code != 0 {
		t.Fatalf("rm by a path from here: %d %s", code, errs)
	}
	if err := os.Remove(filepath.Join(root, "talk", "b.mp3")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := seek(t, "ls"); code != 0 || !strings.Contains(out, "talk/b.mp3  (gone)") {
		t.Errorf("ls: %s", out)
	}
	if code, _, errs := seek(t, "rm", "-q", "--missing"); code != 0 {
		t.Fatalf("rm --missing: %d %s", code, errs)
	}
	if _, out, _ := seek(t, "ls"); strings.TrimSpace(out) != "" {
		t.Errorf("ls after rm: %q, want nothing", out)
	}
	if code, _, _ := seek(t, "rm", "nope.mp3"); code != exitError {
		t.Errorf("rm of a file not indexed: exit %d", code)
	}
}

func TestHelp(t *testing.T) {
	code, out, _ := seek(t, "index", "-h")
	if code != 0 || !strings.Contains(out, "-f, --force") || !strings.Contains(out, "--ext LIST") {
		t.Errorf("index -h: %d\n%s", code, out)
	}
	if code, out, _ := seek(t, "-h"); code != 0 || !strings.Contains(out, "serve") {
		t.Errorf("-h: %d\n%s", code, out)
	}
}
