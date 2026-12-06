// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for yt-dlp: copied as yt-dlp into
// a directory alone on PATH, it acts as fakeYtdlp says.
func TestMain(m *testing.M) {
	if log := os.Getenv("MEDIA_FAKE_YTDLP"); log != "" {
		os.Exit(fakeYtdlp(log, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeYtdlp logs its arguments, one per line, and then fails when asked to
// with --fail, lists one entry under --simulate, or else writes that entry
// into the -P directory and prints its path.
func fakeYtdlp(log string, args []string) int {
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 9
	}
	_, _ = fmt.Fprintln(f, strings.Join(args, "\n"))
	_ = f.Close()
	switch {
	case slices.Contains(args, "--fail"):
		_, _ = fmt.Fprintln(os.Stderr, "ERROR: [youtube] x: This video is unavailable")
		return 1
	case slices.Contains(args, "--simulate"):
		fmt.Println("001. First")
		return 0
	}
	path, err := filepath.Abs(filepath.Join(args[slices.Index(args, "-P")+1], "001. First.mp3"))
	if err != nil || os.WriteFile(path, nil, 0o644) != nil {
		return 9
	}
	fmt.Println(path)
	return 0
}

// fakeYtdlpOnPath puts the stand-in first and alone on PATH and returns the
// file it logs its arguments to.
func fakeYtdlpOnPath(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	in, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(filepath.Join(bin, name), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv("MEDIA_FAKE_YTDLP", log)
	t.Setenv("PATH", bin)
	return log
}

func TestFetch(t *testing.T) {
	log := fakeYtdlpOnPath(t)
	dir := t.TempDir()

	// The path of what was fetched on standard output; the arguments after
	// -- go to yt-dlp, before the URLs.
	code, out, errs := capture(t, "fetch", "-q", "-d", dir, "https://example.com/v",
		"--", "--playlist-items", "1-3")
	if want := filepath.Join(dir, "001. First.mp3") + "\n"; code != 0 || out != want {
		t.Fatalf("exit %d, printed %q, want %q: %s", code, out, want, errs)
	}
	args := string(read(t, log))
	for _, want := range []string{
		"--download-archive\n" + filepath.Join(dir, ".fetched-audio") + "\n",
		"--audio-format\nmp3\n",
		"--playlist-items\n1-3\n--\nhttps://example.com/v\n",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("yt-dlp got no %q:\n%s", want, args)
		}
	}

	// -n lists what would be fetched and prints no path.
	code, out, errs = capture(t, "fetch", "-n", "--video", "-d", dir, "https://example.com/p")
	if code != 0 || out != "" ||
		!strings.Contains(errs, "would fetch "+filepath.Join(dir, "001. First.mp4")) {
		t.Errorf("-n: exit %d, printed %q: %s", code, out, errs)
	}

	// A failure of yt-dlp is one of media; its own error shows under -q.
	code, _, errs = capture(t, "fetch", "-q", "-d", dir, "https://example.com/v", "--", "--fail")
	if code != exitError || !strings.Contains(errs, "This video is unavailable") {
		t.Errorf("a failure: exit %d: %s", code, errs)
	}
}

// After the operands, -- starts the arguments for yt-dlp; elsewhere a flag
// after an operand is still a mistake.
func TestPassthrough(t *testing.T) {
	for _, pass := range []bool{true, false} {
		f := newFlags("x")
		f.passthrough = pass
		var quiet bool
		f.boolVar(&quiet, "q", "quiet", "")
		ops, err := f.parse([]string{"-q", "u1", "u2", "--", "--playlist-items", "1-3"})
		switch {
		case pass && (err != nil || !slices.Equal(ops, []string{"u1", "u2"}) ||
			!slices.Equal(f.rest, []string{"--playlist-items", "1-3"})):
			t.Errorf("passthrough: %q, rest %q, %v", ops, f.rest, err)
		case !pass && err == nil:
			t.Errorf("without passthrough, -- after an operand was taken: %q", ops)
		}
	}
}
