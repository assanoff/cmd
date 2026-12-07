// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
)

// needFFmpeg skips a test that runs ffmpeg where there is none, and under
// -short.
func needFFmpeg(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs ffmpeg")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
}

// makeFile has ffmpeg write path from lavfi sources.
func makeFile(t *testing.T, path string, args ...string) {
	t.Helper()
	all := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
	if out, err := exec.Command("ffmpeg", append(all, path)...).CombinedOutput(); err != nil {
		t.Skipf("cannot make %s: %v %s", filepath.Base(path), err, out)
	}
}

// silenceThenTone is two seconds of silence, then two of a tone.
func silenceThenTone(t *testing.T, path string) {
	makeFile(t, path,
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=2",
		"-f", "lavfi", "-i", "sine=f=440:r=44100:d=2",
		"-filter_complex", "[0][1]concat=n=2:v=0:a=1", "-c:a", "libmp3lame", "-b:a", "64k")
}

func length(t *testing.T, path string) time.Duration {
	t.Helper()
	info, err := ffmpeg.Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Duration
}

func TestTrim(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	quiet := filepath.Join(dir, "quiet.mp3")
	silenceThenTone(t, quiet)
	loud := filepath.Join(dir, "loud.mp3")
	makeFile(t, loud, "-f", "lavfi", "-i", "sine=f=440:r=44100:d=2",
		"-c:a", "libmp3lame", "-b:a", "64k")

	// Beside the source: only what had silence to lose.
	code, out, errs := capture(t, "trim", "-q", dir)
	want := filepath.Join(dir, "quiet-trim.mp3")
	if code != 0 || strings.TrimSpace(out) != want {
		t.Fatalf("exit %d, printed %q: %s", code, out, errs)
	}
	if d := length(t, want); d < 1800*time.Millisecond || d > 2300*time.Millisecond {
		t.Errorf("trimmed to %v, want about 2s", d)
	}
	if code, out, _ := capture(t, "trim", "-q", dir); code != 0 || out != "" {
		t.Errorf("second run: exit %d, printed %q", code, out)
	}

	// Into a directory: every file, cut or not, so the directory is whole.
	outDir := filepath.Join(dir, "out")
	code, out, errs = capture(t, "trim", "-q", "-d", outDir, quiet, loud)
	if code != 0 || out != filepath.Join(outDir, "quiet.mp3")+"\n"+
		filepath.Join(outDir, "loud.mp3")+"\n" {
		t.Fatalf("-d: exit %d, printed %q: %s", code, out, errs)
	}
	if !bytes.Equal(read(t, loud), read(t, filepath.Join(outDir, "loud.mp3"))) {
		t.Error("-d changed a file that had nothing to cut")
	}

	// In place: the original kept as .bkp, the date kept.
	day := time.Date(2026, 3, 19, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(quiet, day, day); err != nil {
		t.Fatal(err)
	}
	before := read(t, quiet)
	if code, _, errs := capture(t, "trim", "-q", "-i", quiet); code != 0 {
		t.Fatalf("-i: exit %d: %s", code, errs)
	}
	if !bytes.Equal(read(t, quiet+".bkp"), before) {
		t.Error("-i kept no copy of the original")
	}
	if info, _ := os.Stat(quiet); !info.ModTime().Equal(day) {
		t.Errorf("-i dated the file %v, want %v", info.ModTime(), day)
	}
	if d := length(t, quiet); d > 2300*time.Millisecond {
		t.Errorf("-i left %v", d)
	}

	// -n writes nothing.
	again := filepath.Join(dir, "again.mp3")
	silenceThenTone(t, again)
	if code, out, _ := capture(t, "trim", "-n", "-q", again); code != 0 || out != "" ||
		exists(filepath.Join(dir, "again-trim.mp3")) {
		t.Errorf("-n: exit %d, printed %q, or wrote", code, out)
	}
}

func TestAudio(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "talk.mp4")
	makeFile(t, video,
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:d=1",
		"-f", "lavfi", "-i", "sine=f=440:r=44100:d=1",
		"-c:v", "mpeg4", "-c:a", "aac", "-shortest")

	code, out, errs := capture(t, "audio", "-q", dir)
	want := filepath.Join(dir, "talk.mp3")
	if code != 0 || strings.TrimSpace(out) != want {
		t.Fatalf("exit %d, printed %q: %s", code, out, errs)
	}
	if d := length(t, want); d < 800*time.Millisecond {
		t.Errorf("the sound is %v long", d)
	}
	if code, out, _ := capture(t, "audio", "-q", video); code != 0 || out != "" {
		t.Errorf("second run: exit %d, printed %q", code, out)
	}
	if code, _, errs := capture(t, "audio", "-q", want); code == 0 ||
		!strings.Contains(errs, "is an MP3 already") {
		t.Errorf("an MP3 into itself: exit %d: %s", code, errs)
	}
}

func TestCover(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	wide := filepath.Join(dir, "wide.png")
	makeFile(t, wide, "-f", "lavfi", "-i", "color=c=orange:s=640x360", "-frames:v", "1")
	video := filepath.Join(dir, "clip.mp4")
	makeFile(t, video, "-f", "lavfi", "-i", "testsrc=size=320x180:rate=10:d=1",
		"-c:v", "mpeg4")
	photo := filepath.Join(dir, "photo.jpg")
	makeFile(t, photo, "-f", "lavfi", "-i", "color=c=blue:s=300x200", "-frames:v", "1")

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{wide}, filepath.Join(dir, "wide.jpg")},
		// The moment asked for is past the end: the first frame does.
		{[]string{"--at", "0:30", video}, filepath.Join(dir, "clip.jpg")},
		// A cover never takes its source's place.
		{[]string{photo}, filepath.Join(dir, "photo-100.jpg")},
	} {
		args := append([]string{"cover", "-q", "--size", "100"}, c.args...)
		code, out, errs := capture(t, args...)
		if code != 0 || strings.TrimSpace(out) != c.want {
			t.Fatalf("%q: exit %d, printed %q: %s", c.args, code, out, errs)
		}
		if w, h := size(t, c.want); w != 100 || h != 100 {
			t.Errorf("%s is %dx%d", filepath.Base(c.want), w, h)
		}
	}
	if code, out, _ := capture(t, "cover", "-q", "--size", "100", wide); code != 0 || out != "" {
		t.Errorf("second run: exit %d, printed %q", code, out)
	}
	// An MP3 without a cover has nothing to take, and says so.
	bare := filepath.Join(dir, "bare.mp3")
	silenceThenTone(t, bare)
	if code, _, errs := capture(t, "cover", "-q", bare); code != exitError ||
		!strings.Contains(errs, "bare.mp3 has no picture to take") {
		t.Errorf("an MP3 without a cover: exit %d: %s", code, errs)
	}
}

func size(t *testing.T, path string) (w, h int) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	ws, hs, _ := strings.Cut(strings.TrimSpace(string(out)), ",")
	w, _ = strconv.Atoi(ws)
	h, _ = strconv.Atoi(hs)
	return w, h
}
