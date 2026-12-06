// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMetadataBoundaries(t *testing.T) {
	got := string(Metadata([]Chapter{
		{Start: 0, Title: "a=b; #1"},
		{Start: 5 * time.Second, Title: "c"},
	}, 9500*time.Millisecond))
	for _, want := range []string{
		"START=0\nEND=4999\ntitle=a\\=b\\; \\#1\n",
		"START=5000\nEND=9500\ntitle=c\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("metadata lacks %q:\n%s", want, got)
		}
	}
}

// TestWriteKeepsDate writes chapters into a real file: they must read back,
// and the file must keep its date, which a feed dates the episode by.
func TestWriteKeepsDate(t *testing.T) {
	if testing.Short() {
		t.Skip("runs ffmpeg")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "a.mp3")
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", "8",
		"-c:a", "libmp3lame", "-b:a", "64k", path).CombinedOutput(); err != nil {
		t.Skipf("cannot make a test file: %v %s", err, out)
	}
	day := time.Date(2026, 3, 19, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, day, day); err != nil {
		t.Fatal(err)
	}
	chs := []Chapter{{Start: 0, Title: "One"}, {Start: 4 * time.Second, Title: "Two = 2"}}
	if err := Write(path, chs, Options{Title: "Mix"}); err != nil {
		t.Fatal(err)
	}
	info, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Chapters) != 2 || info.Chapters[1].Title != "Two = 2" ||
		info.Chapters[1].Start != 4*time.Second || info.Title != "Mix" {
		t.Errorf("read back %+v", info)
	}
	st, _ := os.Stat(path)
	if !st.ModTime().Equal(day) {
		t.Errorf("date changed to %v", st.ModTime())
	}
}
