// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
)

// capture runs media with args and returns its exit code, standard output
// and standard error.
func capture(t *testing.T, args ...string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	stdout, stderr = &o, &e
	t.Cleanup(func() { stdout, stderr = os.Stdout, os.Stderr })
	code = run(context.Background(), args)
	return code, o.String(), e.String()
}

func TestUsage(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{nil, exitUsage, "usage: media"},
		{[]string{"-h"}, 0, "chapters"},
		{[]string{"nope"}, exitUsage, `unknown command "nope"`},
		{[]string{"chapters", "-h"}, 0, "--title text"},
		// A flag after an operand is a mistake, not a tracklist named --title.
		{[]string{"chapters", "set.mp3", "--title", "x"}, exitUsage, "flags go first"},
		{[]string{"chapters"}, exitUsage, "takes an audio file"},
	} {
		code, out, errs := capture(t, c.args...)
		if code != c.code || !strings.Contains(out+errs, c.want) {
			t.Errorf("media %q: exit %d, want %d with %q:\n%s%s",
				c.args, code, c.code, c.want, out, errs)
		}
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
	list := filepath.Join(dir, "Set.pl")
	write(t, list, "Set\n\nA set.\n\n1. 0:00:00 A - B\n2. 0:00:03 C - D\n")

	code, out, errs := capture(t, "chapters", "-q", audio)
	if code != 0 || strings.TrimSpace(out) != audio {
		t.Fatalf("exit %d, printed %q: %s", code, out, errs)
	}
	info, err := ffmpeg.Probe(audio)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Chapters) != 2 || info.Chapters[1].Title != "C — D" {
		t.Fatalf("chapters = %+v", info.Chapters)
	}

	before := read(t, audio)
	if code, out, _ := capture(t, "chapters", "-q", audio); code != 0 || out != "" {
		t.Fatalf("second run: exit %d, printed %q", code, out)
	}
	if !bytes.Equal(before, read(t, audio)) {
		t.Error("a second run rewrote a file that already had its chapters")
	}

	write(t, list, "Set\n\nA set.\n\n1. 0:00:00 A - B\n2. 0:00:04 C - D\n")
	if code, _, _ := capture(t, "chapters", "-n", "-q", audio); code != 0 {
		t.Fatalf("-n: exit %d", code)
	}
	if !bytes.Equal(before, read(t, audio)) {
		t.Error("-n changed the file")
	}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
