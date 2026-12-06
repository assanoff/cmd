// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
)

func TestLabel(t *testing.T) {
	for _, c := range []struct {
		track    ffmpeg.Track
		fallback string
		want     string
	}{
		{
			ffmpeg.Track{Path: "a.mp3", Artist: "Trouble Funk", Title: "Pump Me Up"},
			"",
			"Trouble Funk — Pump Me Up",
		},
		// A title tag shaped "Artist - Track" is split before the name is.
		{
			ffmpeg.Track{Path: "x - y.mp3", Title: "Davy DMX - One for the Treble"},
			"",
			"Davy DMX — One for the Treble",
		},
		// The name, without its place in a playlist, and as yt-dlp wrote it
		// on Windows.
		{
			ffmpeg.Track{Path: "007. Artist - What？ Now：Live.mp3"},
			"",
			"Artist — What? Now:Live",
		},
		{ffmpeg.Track{Path: "dir/Intro.mp3"}, "", "Intro"},
		{ffmpeg.Track{Path: "dir/Intro.mp3"}, "DJ Kool", "DJ Kool — Intro"},
		{ffmpeg.Track{Path: "a - b.mp3", Artist: "Tagged"}, "DJ Kool", "Tagged — a - b"},
	} {
		if got := label(c.track, c.fallback); got != c.want {
			t.Errorf("%+v: %q, want %q", c.track, got, c.want)
		}
	}
}

func TestNatural(t *testing.T) {
	names := []string{"10 b.mp3", "2 a.mp3", "b.mp3", "A.mp3", "1 c.mp3", "002 d.mp3"}
	slices.SortStableFunc(names, natural)
	want := []string{"1 c.mp3", "2 a.mp3", "002 d.mp3", "10 b.mp3", "A.mp3", "b.mp3"}
	if !slices.Equal(names, want) {
		t.Errorf("%q, want %q", names, want)
	}
}

func TestDefaultMixName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Late Set")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		title    string
		operands []string
		want     string
	}{
		{"Late Set: 12", []string{dir}, "Late Set 12.mp3"},
		{"", []string{dir}, "Late Set.mp3"},
		{"", []string{"a.mp3", "b.mp3"}, "Mix.mp3"},
		{"...", nil, "Mix.mp3"},
	} {
		if got := defaultMixName(c.title, c.operands); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.title, c.operands, got, c.want)
		}
	}
}

// tone writes a mono MP3 of a tone this long, tagged with title when it is
// not empty.
func tone(t *testing.T, path, secs, title string) {
	args := []string{"-f", "lavfi", "-i", "sine=f=440:r=44100:d=" + secs}
	if title != "" {
		args = append(args, "-metadata", "title="+title)
	}
	makeFile(t, path, append(args, "-c:a", "libmp3lame", "-q:a", "4")...)
}

func TestMix(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	set := filepath.Join(dir, "set")
	if err := os.Mkdir(set, 0o755); err != nil {
		t.Fatal(err)
	}
	tone(t, filepath.Join(set, "001. Opening.mp3"), "3", "Late Act - Opening")
	tone(t, filepath.Join(set, "002. Barry Can't Swim - Kimpton.mp3"), "2", "")
	tone(t, filepath.Join(set, "010. Closing.mp3"), "2", "")
	cover := filepath.Join(dir, "cover.png")
	makeFile(t, cover, "-f", "lavfi", "-i", "color=c=red:s=64x64", "-frames:v", "1")
	t.Chdir(dir)

	// Copied: each chapter starts where the packets before it end.
	code, out, errs := capture(t, "mix", "-q", "--cover", cover, "set")
	if code != 0 || out != "set.mp3\nset.pl\n" {
		t.Fatalf("exit %d, printed %q: %s", code, out, errs)
	}
	info, err := ffmpeg.Probe("set.mp3")
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{"Late Act — Opening", "Barry Can't Swim — Kimpton", "Closing"}
	var at time.Duration
	for i, name := range []string{
		"001. Opening.mp3", "002. Barry Can't Swim - Kimpton.mp3", "010. Closing.mp3",
	} {
		if i >= len(info.Chapters) {
			t.Fatalf("%d chapters: %+v", len(info.Chapters), info.Chapters)
		}
		ch := info.Chapters[i]
		if ch.Title != titles[i] || (ch.Start-at).Abs() > 2*time.Millisecond {
			t.Errorf("chapter %d: %q at %v, want %q at %v", i, ch.Title, ch.Start, titles[i], at)
		}
		coded, err := ffmpeg.CodedLength(filepath.Join(set, name))
		if err != nil {
			t.Fatal(err)
		}
		at += coded
	}
	if info.Title != "set" || !info.HasCover {
		t.Errorf("title %q, cover %v", info.Title, info.HasCover)
	}
	pl := string(read(t, "set.pl"))
	if !strings.HasPrefix(pl, "set\n\n3 tracks\n\n1. 0:00:00 Late Act — Opening\n") {
		t.Errorf("set.pl:\n%s", pl)
	}

	// Again: nothing to do; with a track changed, -n says what it would do.
	if code, out, _ := capture(t, "mix", "-q", "--cover", cover, "set"); code != 0 || out != "" {
		t.Errorf("second run: exit %d, printed %q", code, out)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(set, "010. Closing.mp3"), later, later); err != nil {
		t.Fatal(err)
	}
	code, out, errs = capture(t, "mix", "-n", "--cover", cover, "set")
	if code != 0 || out != "" || !strings.Contains(errs, "would join 3 tracks") {
		t.Errorf("-n: exit %d, printed %q: %s", code, out, errs)
	}

	// Encoded: a stereo track after a mono one makes the set stereo, and
	// each chapter starts where the tracks before it end playing.
	stereo := filepath.Join(dir, "stereo.m4a")
	makeFile(t, stereo, "-f", "lavfi", "-i", "sine=f=660:r=48000:d=2", "-ac", "2", "-c:a", "aac")
	first := filepath.Join(set, "001. Opening.mp3")
	code, out, errs = capture(t, "mix", "-q", "-o", "mixed.mp3", first, stereo)
	if code != 0 || out != "mixed.mp3\nmixed.pl\n" {
		t.Fatalf("encoded: exit %d, printed %q: %s", code, out, errs)
	}
	if n := channels(t, "mixed.mp3"); n != 2 {
		t.Errorf("the set has %d channels, want 2", n)
	}
	info, err = ffmpeg.Probe("mixed.mp3")
	if err != nil {
		t.Fatal(err)
	}
	played := length(t, first)
	if len(info.Chapters) != 2 || (info.Chapters[1].Start-played).Abs() > 2*time.Millisecond {
		t.Errorf("encoded chapters %+v, the first track %v long", info.Chapters, played)
	}

	// A track named as the mix would be written over.
	before := read(t, first)
	code, _, errs = capture(t, "mix", "-q", "-o", first, first, stereo)
	if code != exitUsage || !bytes.Equal(read(t, first), before) {
		t.Errorf("the mix over its track: exit %d: %s", code, errs)
	}
}

// channels reads how many channels the sound of path has.
func channels(t *testing.T, path string) int {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=channels", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}
