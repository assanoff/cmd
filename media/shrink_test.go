// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// videoInfo reads the first video stream's codec, height and frame rate,
// and the first audio stream's channels.
func videoInfo(t *testing.T, path string) (codec string, height int, fps string, channels int) {
	t.Helper()
	probe := func(sel, entries string) []string {
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", sel,
			"-show_entries", entries, "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(out)), ",")
	}
	v := probe("v:0", "stream=codec_name,height,r_frame_rate")
	a := probe("a:0", "stream=channels")
	height, _ = strconv.Atoi(v[1])
	channels, _ = strconv.Atoi(a[0])
	return v[0], height, v[2], channels
}

func TestShrink(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	big := filepath.Join(dir, "talk.mkv")
	makeFile(t, big,
		"-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=60:d=2",
		"-f", "lavfi", "-i", "sine=d=2", "-c:v", "libx264", "-preset", "ultrafast",
		"-crf", "12", "-c:a", "aac", "-ac", "6")

	// Beside the source: HEVC, 720 lines, 30 frames, stereo.
	code, out, errs := capture(t, "shrink", "-q", dir)
	want := filepath.Join(dir, "talk-small.mp4")
	if code != 0 || strings.TrimSpace(out) != want {
		t.Fatalf("exit %d, printed %q: %s", code, out, errs)
	}
	if c, h, fps, ch := videoInfo(t, want); c != "hevc" || h != 720 || fps != "30/1" || ch != 2 {
		t.Errorf("%s is %s %dp at %s, %d channels", filepath.Base(want), c, h, fps, ch)
	}

	// Again: the result is there, and is small itself.
	if code, out, _ := capture(t, "shrink", "-q", dir); code != 0 || out != "" {
		t.Errorf("second run: exit %d, printed %q", code, out)
	}

	// Into a directory: what is small already is copied as it is.
	outDir := filepath.Join(dir, "out")
	code, out, errs = capture(t, "shrink", "-q", "-d", outDir, want)
	copied := filepath.Join(outDir, "talk-small.mp4")
	if code != 0 || strings.TrimSpace(out) != copied ||
		!bytesEqualFiles(t, want, copied) {
		t.Errorf("-d of a small one: exit %d, printed %q: %s", code, out, errs)
	}

	// In place: the original into the trash, the result in its place with
	// its date, the extension now .mp4.
	var trashed []string
	real := toTrash
	toTrash = func(path string) error {
		trashed = append(trashed, path)
		return os.Remove(path)
	}
	t.Cleanup(func() { toTrash = real })
	day := time.Date(2026, 3, 19, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(big, day, day); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	code, out, errs = capture(t, "shrink", "-q", "-i", big)
	inPlace := filepath.Join(dir, "talk.mp4")
	if code != 0 || strings.TrimSpace(out) != inPlace || len(trashed) != 1 || exists(big) {
		t.Fatalf("-i: exit %d, printed %q, trashed %q: %s", code, out, trashed, errs)
	}
	if info, err := os.Stat(inPlace); err != nil || !info.ModTime().Equal(day) {
		t.Errorf("-i: %v, dated %v", err, info.ModTime())
	}

	// -n writes nothing.
	again := filepath.Join(dir, "again.mkv")
	makeFile(t, again, "-f", "lavfi", "-i", "testsrc2=s=1280x960:r=25:d=1",
		"-c:v", "libx264", "-preset", "ultrafast")
	if code, out, _ := capture(t, "shrink", "-n", "-q", again); code != 0 || out != "" ||
		exists(filepath.Join(dir, "again-small.mp4")) {
		t.Errorf("-n: exit %d, printed %q, or wrote", code, out)
	}
}

func bytesEqualFiles(t *testing.T, a, b string) bool {
	t.Helper()
	return string(read(t, a)) == string(read(t, b))
}

func TestHuman(t *testing.T) {
	for n, want := range map[int64]string{
		512: "512 B", 2048: "2 KB", 310 << 20: "310 MB", 1288490189: "1.2 GB",
	} {
		if got := human(n); got != want {
			t.Errorf("human(%d) = %q, want %q", n, got, want)
		}
	}
}
