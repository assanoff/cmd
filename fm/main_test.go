// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/ffmpeg"
	"github.com/assanoff/cmd/fm/internal/library"
)

func fakeMP3() []byte {
	f := make([]byte, 417)
	copy(f, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(f, 384)
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func modTime(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

// TestGenIsIdempotent: a second run writes nothing, -n writes nothing,
// -f writes everything again.
func TestGenIsIdempotent(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "show", "One.mp3"), fakeMP3())
	mustWrite(t, filepath.Join(root, "show", "One.pl"), []byte("One\n\n1. 0:00 A\n"))
	lib, err := library.Open(root, library.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := lib.Show("show")
	if err != nil {
		t.Fatal(err)
	}
	l := feed.Links{Base: "http://h", GUIDBase: "http://h", Prefix: "/radio"}
	feedPath := filepath.Join(root, "show", "feed.xml")

	dry := switches{dry: true, quiet: true}
	if err := gen(s, l, &dry); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(feedPath); err == nil {
		t.Fatal("-n wrote the feed")
	}

	sw := switches{quiet: true}
	if err := gen(s, l, &sw); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(feedPath, old, old); err != nil {
		t.Fatal(err)
	}
	if err := gen(s, l, &sw); err != nil {
		t.Fatal(err)
	}
	if !modTime(t, feedPath).Equal(old) {
		t.Error("an unchanged feed was written again")
	}
	force := switches{force: true, quiet: true}
	if err := gen(s, l, &force); err != nil {
		t.Fatal(err)
	}
	if modTime(t, feedPath).Equal(old) {
		t.Error("-f did not write the feed")
	}
}

// TestChaptersIsIdempotent writes chapters into a real file, then runs
// again: the file must be left as it is.
func TestChaptersIsIdempotent(t *testing.T) {
	if testing.Short() {
		t.Skip("runs ffmpeg")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "Set.mp3")
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", "6",
		"-c:a", "libmp3lame", "-b:a", "64k", audio).CombinedOutput(); err != nil {
		t.Skipf("cannot make a test file: %v %s", err, out)
	}
	mustWrite(t, filepath.Join(dir, "Set.pl"),
		[]byte("Set\n\nA set.\n\n1. 0:00:00 A - B\n2. 0:00:03 C - D\n"))

	o := chaptersOpts{sw: switches{quiet: true}}
	if err := chaptersFile(audio, &o); err != nil {
		t.Fatal(err)
	}
	info, err := ffmpeg.Probe(audio)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Chapters) != 2 || info.Chapters[1].Title != "C — D" {
		t.Fatalf("chapters = %+v", info.Chapters)
	}

	before, _ := os.ReadFile(audio)
	if err := chaptersFile(audio, &o); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(audio)
	if !bytes.Equal(before, after) {
		t.Error("a second run rewrote a file that already had its chapters")
	}

	mustWrite(t, filepath.Join(dir, "Set.pl"),
		[]byte("Set\n\nA set.\n\n1. 0:00:00 A - B\n2. 0:00:04 C - D\n"))
	dry := chaptersOpts{sw: switches{dry: true, quiet: true}}
	if err := chaptersFile(audio, &dry); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(audio); !bytes.Equal(now, after) {
		t.Error("-n changed the file")
	}
}

func TestListenAddr(t *testing.T) {
	for _, c := range []struct{ addr, want string }{
		{"", ":3224"},
		{"127.0.0.1", "127.0.0.1:3224"},
		{"::1", "[::1]:3224"},
		{"[::1]", "[::1]:3224"},
		{"127.0.0.1:3299", "127.0.0.1:3299"},
		{":8080", ":8080"},
	} {
		if got := listenAddr(c.addr, "3224"); got != c.want {
			t.Errorf("listenAddr(%q) = %q, want %q", c.addr, got, c.want)
		}
	}
}

// A flag after an operand is the caller's mistake, not a file named -n; after
// "--" it is a name like any other, and "-" alone is standard input.
func TestOperands(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
		bad  bool
	}{
		{args: []string{"-f", "."}, want: []string{"."}},
		{args: nil, want: nil},
		{args: []string{".", "-f"}, bad: true},
		{args: []string{".", "radio", "--dry-run"}, bad: true},
		{args: []string{"--", "-odd.mp3"}, want: []string{"-odd.mp3"}},
		{args: []string{"-f", "--", ".", "-n"}, want: []string{".", "-n"}},
		{args: []string{"set.mp3", "-"}, want: []string{"set.mp3", "-"}},
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		var sw switches
		sw.register(fs, "redo")
		if err := fs.Parse(c.args); err != nil {
			t.Fatal(err)
		}
		got, err := operands(fs, c.args)
		switch {
		case c.bad && !errors.As(err, new(usageError)):
			t.Errorf("%q: %v, want a usage error", c.args, err)
		case !c.bad && (err != nil || !slices.Equal(got, c.want)):
			t.Errorf("%q: %q, %v; want %q", c.args, got, err, c.want)
		}
	}
}
