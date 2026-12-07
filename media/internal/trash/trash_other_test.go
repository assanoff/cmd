// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

//go:build !windows && !darwin

package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without gio a file goes into the home trash with a note of where it was.
func TestPutHomeTrash(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("PATH", "")
	path := filepath.Join(t.TempDir(), "a b.mp4")
	for range 2 {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Put(path); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a b.mp4", "a b 2.mp4"} {
		if _, err := os.Stat(filepath.Join(data, "Trash", "files", name)); err != nil {
			t.Error(err)
		}
	}
	note, err := os.ReadFile(filepath.Join(data, "Trash", "info", "a b.mp4.trashinfo"))
	if err != nil || !strings.Contains(string(note), "Path="+filepath.Dir(path)) ||
		!strings.Contains(string(note), "a%20b.mp4") {
		t.Errorf("note %q, %v", note, err)
	}
}
