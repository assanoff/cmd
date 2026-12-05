// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/assanoff/cmd/ai/internal/walk"
)

func TestFormat(t *testing.T) {
	hear := []string{"srt", "text", "json", "vtt"}
	for _, tc := range []struct {
		flag, out, want string
	}{
		{"", "", "srt"},             // the default
		{"json", "", "json"},        // the flag
		{"", "talk.json", "json"},   // the extension of -o
		{"", "talk.TXT", "text"},    // .txt is text
		{"vtt", "talk.json", "vtt"}, // the flag wins
		{"", "talk.md", "srt"},      // not a format hear has
		{"", "transcript", "srt"},   // no extension at all
		{"", "dir.d/talk", "srt"},   // a dot in a directory is not an extension
	} {
		if got := Format(tc.flag, tc.out, "srt", hear...); got != tc.want {
			t.Errorf("Format(%q, %q) = %q, want %q", tc.flag, tc.out, got, tc.want)
		}
	}
}

// A failed write leaves the destination as it was: absent, or the old file.
// Otherwise a half transcript left by an interrupt would count as done, and
// every later run would skip it.
func TestWriteOutputIsAllOrNothing(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "sub", "talk.srt")
	boom := errors.New("interrupted")

	err := WriteOutput(out, func(w io.Writer) error {
		_, _ = io.WriteString(w, "half a transcr")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a failed write left %s behind", out)
	}

	write := func(s string) error {
		return WriteOutput(out, func(w io.Writer) error {
			_, err := io.WriteString(w, s)
			return err
		})
	}
	if err := write("whole\n"); err != nil {
		t.Fatal(err)
	}
	_ = WriteOutput(out, func(w io.Writer) error {
		_, _ = io.WriteString(w, "partial")
		return boom
	})
	if b, _ := os.ReadFile(out); string(b) != "whole\n" {
		t.Errorf("%s = %q after a failed rewrite, want the old content", out, b)
	}

	// Nothing else is left in the directory: no temporary file survives.
	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory holds %v, want only talk.srt", names)
	}
}

// "ai hear -f srt" from before 0.7 reads as --force and a file called srt.
// Saying so beats "no such file".
func TestJobsExplainsTheOldFormatFlag(t *testing.T) {
	t.Chdir(t.TempDir())

	_, err := Jobs(walk.Request{Args: []string{"srt"}})
	if _, ok := errors.AsType[UsageError](err); !ok {
		t.Fatalf("err = %v, want a usage error", err)
	}
	if !strings.Contains(err.Error(), "--format srt") {
		t.Errorf("err = %q, want it to point at --format srt", err)
	}
}
