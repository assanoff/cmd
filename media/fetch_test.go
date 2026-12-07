// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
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
	dir := args[slices.Index(args, "-P")+1]
	path, err := filepath.Abs(filepath.Join(dir, "001. First.mp3"))
	if err != nil || os.WriteFile(path, nil, 0o644) != nil {
		return 9
	}
	if slices.Contains(args, "--write-info-json") {
		for name, body := range fakeInfo {
			if os.WriteFile(filepath.Join(dir, name+".info.json"), []byte(body), 0o644) != nil {
				return 9
			}
		}
	}
	if thumb := os.Getenv("MEDIA_FAKE_THUMB"); slices.Contains(args, "--write-thumbnail") {
		b, err := os.ReadFile(thumb)
		if err != nil {
			return 9
		}
		for _, name := range []string{"001. First.jpg", ".playlist-picture.jpg"} {
			if os.WriteFile(filepath.Join(dir, name), b, 0o644) != nil {
				return 9
			}
		}
	}
	// The progress, as yt-dlp writes it under --print: on standard output,
	// each update after a carriage return.
	if slices.Contains(args, "--progress") {
		fmt.Print("\r[download]  50.0% of 1.00KiB\r[download] 100% of 1.00KiB in 00:00:00   \n")
	}
	fmt.Println(path)
	return 0
}

// fakeInfo is what the stand-in writes for --write-info-json: a video whose
// chapters are only in its description, and the playlist it is in.
var fakeInfo = map[string]string{
	"001. First": `{"title": "First", "webpage_url": "https://example.com/v",
		"description": "Live at the club.\n0:00 Intro\n1:30 Second song\nThanks"}`,
	".playlist": `{"title": "The List", "description": "", "webpage_url": "https://example.com/p"}`,
}

// fakeYtdlpOnPath puts the stand-in first and alone on PATH, but for the
// directories of the programs named in keep, and returns the file it logs its
// arguments to.
func fakeYtdlpOnPath(t *testing.T, keep ...string) string {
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
	path := []string{bin}
	for _, name := range keep {
		if p, err := exec.LookPath(name); err == nil {
			path = append(path, filepath.Dir(p))
		}
	}
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv("MEDIA_FAKE_YTDLP", log)
	t.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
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

	// The progress yt-dlp writes on standard output goes to standard error.
	code, out, errs = capture(t, "fetch", "-d", dir, "https://example.com/v")
	if want := filepath.Join(dir, "001. First.mp3") + "\n"; code != 0 || out != want ||
		!strings.Contains(errs, "\r[download] 100% of 1.00KiB") {
		t.Errorf("with progress: exit %d, printed %q: %q", code, out, errs)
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

// --pl makes yt-dlp's metadata into a .pl beside each download and the
// playlist's into .playlist.pl; --cover squares the picture beside it.
func TestFetchSidecars(t *testing.T) {
	needFFmpeg(t)
	thumb := filepath.Join(t.TempDir(), "thumb.jpg")
	makeFile(t, thumb, "-f", "lavfi", "-i", "color=c=red:s=320x180", "-frames:v", "1")
	fakeYtdlpOnPath(t, "ffmpeg", "ffprobe")
	t.Setenv("MEDIA_FAKE_THUMB", thumb)
	dir := t.TempDir()
	if code, _, errs := capture(t, "fetch", "-q", "--pl", "--cover", "-d", dir,
		"https://example.com/p"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	want := "First\n\nLive at the club.\nThanks\n\nhttps://example.com/v\n\n" +
		"1. 0:00:00 Intro\n2. 0:01:30 Second song\n"
	if got := string(read(t, filepath.Join(dir, "001. First.pl"))); got != want {
		t.Errorf("001. First.pl:\n%s\nwant\n%s", got, want)
	}
	got := string(read(t, filepath.Join(dir, ".playlist.pl")))
	if !strings.HasPrefix(got, "The List\n") || !strings.Contains(got, "https://example.com/p") {
		t.Errorf(".playlist.pl: %q", got)
	}
	if exists(filepath.Join(dir, "001. First.info.json")) {
		t.Error("the .info.json was left behind")
	}
	for _, f := range []string{"001. First.jpg", ".playlist.jpg"} {
		if w, h := size(t, filepath.Join(dir, f)); w != coverSize || h != coverSize {
			t.Errorf("%s is %dx%d", f, w, h)
		}
	}
	if exists(filepath.Join(dir, ".playlist-picture.jpg")) {
		t.Error("the playlist's picture was left behind")
	}

	// yt-dlp fetches the playlist's picture again, and its metadata: the
	// cover and the .pl, which come out the same, keep their dates.
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, f := range []string{".playlist.jpg", ".playlist.pl"} {
		if err := os.Chtimes(filepath.Join(dir, f), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errs := capture(t, "fetch", "-q", "--pl", "--cover", "-d", dir,
		"https://example.com/p"); code != 0 {
		t.Fatalf("again: exit %d: %s", code, errs)
	}
	for _, f := range []string{".playlist.jpg", ".playlist.pl"} {
		if info, err := os.Stat(filepath.Join(dir, f)); err != nil || !info.ModTime().Equal(old) {
			t.Errorf("%s was written again (%v)", f, err)
		}
	}
}

// The site's own chapters win over a tracklist in the description, which is
// taken out of it all the same; an address the description has already is
// not added again.
func TestWritePL(t *testing.T) {
	stem := filepath.Join(t.TempDir(), "set")
	info := `{"title": "Set", "webpage_url": "https://example.com/v",
		"description": "At https://example.com/v\n0:00 Wrong\n1:00 Wrong too",
		"chapters": [{"start_time": 0, "title": "A"}, {"start_time": 65.5, "title": "B"}]}`
	if err := os.WriteFile(stem+".info.json", []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writePL(stem); err != nil {
		t.Fatal(err)
	}
	want := "Set\n\nAt https://example.com/v\n\n1. 0:00:00 A\n2. 0:01:05 B\n"
	if got := string(read(t, stem+".pl")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// No metadata, no .pl and no error.
	if err := writePL(filepath.Join(t.TempDir(), "none")); err != nil {
		t.Error(err)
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
