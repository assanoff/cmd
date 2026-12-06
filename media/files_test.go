// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A directory gives the files of a kind directly in it, or all below it with
// -r, never a hidden one; a file is taken as named.
func TestCollect(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"a.mp3", "B.MP3", "notes.txt", ".media-123.mp3",
		"sub/c.mp3", ".seek/d.mp3",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, path, "x")
	}
	names := func(ins []input) []string {
		var out []string
		for _, in := range ins {
			r, _ := filepath.Rel(dir, in.path)
			out = append(out, filepath.ToSlash(r))
		}
		return out
	}
	for _, c := range []struct {
		recursive bool
		want      []string
	}{
		{false, []string{"B.MP3", "a.mp3"}},
		{true, []string{"B.MP3", "a.mp3", "sub/c.mp3"}},
	} {
		ins, err := collect([]string{dir}, audioExts, c.recursive)
		if err != nil {
			t.Fatal(err)
		}
		if got := names(ins); !slices.Equal(got, c.want) {
			t.Errorf("recursive %v: %q, want %q", c.recursive, got, c.want)
		}
	}
	ins, err := collect([]string{filepath.Join(dir, "notes.txt")}, audioExts, false)
	if err != nil || len(ins) != 1 {
		t.Errorf("a file named outright: %v, %v", ins, err)
	}
	if _, err := collect([]string{filepath.Join(dir, "nope")}, audioExts, false); err == nil {
		t.Error("a missing operand was no error")
	}
}

// Below -d a result keeps the place its source had below its operand.
func TestDest(t *testing.T) {
	in := input{path: filepath.Join("tracks", "side", "a.mp3"), root: "tracks"}
	for _, c := range []struct {
		out  outFlags
		want string
	}{
		{outFlags{}, filepath.Join("tracks", "side", "a.wav")},
		{outFlags{dir: "out"}, filepath.Join("out", "side", "a.wav")},
		{outFlags{output: "x.wav"}, "x.wav"},
	} {
		if got := c.out.dest(in, "a.wav"); got != c.want {
			t.Errorf("%+v: %s, want %s", c.out, got, c.want)
		}
	}
}

// The paths of a batch come out in the order of its jobs, however they
// finish, and a failure stops none of the others.
func TestBatchOrder(t *testing.T) {
	var out, errs bytes.Buffer
	stdout, stderr = &out, &errs
	t.Cleanup(func() { stdout, stderr = os.Stdout, os.Stderr })

	jobs := []job{{"a", "1"}, {"b", "2"}, {"c", "3"}, {"d", "4"}}
	err := batch(jobs, 4, &switches{quiet: true}, func(j job) (bool, error) {
		// The first job finishes last.
		if j.src == "a" {
			time.Sleep(50 * time.Millisecond)
		}
		if j.src == "c" {
			return false, os.ErrPermission
		}
		return true, nil
	})
	if err == nil || !strings.Contains(err.Error(), "1 file of 4 failed") {
		t.Errorf("err = %v", err)
	}
	if got := out.String(); got != "1\n2\n4\n" {
		t.Errorf("printed %q, want the jobs' order", got)
	}
	if !strings.Contains(errs.String(), "c: permission denied") {
		t.Errorf("the failure was not reported under -q: %q", errs.String())
	}
}

// -o and -d and -i are three answers to one question.
func TestOutFlagsCheck(t *testing.T) {
	one := []input{{path: "a.mp3"}}
	two := []input{{path: "a.mp3"}, {path: "b.mp3"}}
	for _, c := range []struct {
		out     outFlags
		ins     []input
		inPlace bool
		ok      bool
	}{
		{outFlags{}, two, false, true},
		{outFlags{output: "x.mp3"}, one, false, true},
		{outFlags{output: "x.mp3"}, two, false, false},
		{outFlags{output: "x.mp3", dir: "d"}, one, false, false},
		{outFlags{dir: "d"}, two, true, false},
		{outFlags{}, two, true, true},
	} {
		if err := c.out.check(c.ins, c.inPlace); (err == nil) != c.ok {
			t.Errorf("%+v with %d inputs, -i %v: %v", c.out, len(c.ins), c.inPlace, err)
		}
	}
}
