// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package walk

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// list writes a --files-from list into dir and returns its path.
func list(t *testing.T, dir string, lines ...string) string {
	t.Helper()

	p := filepath.Join(dir, "hear.list")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// ins is the inputs of jobs relative to root, with forward slashes.
func ins(t *testing.T, root string, jobs []Job) []string {
	t.Helper()

	var got []string
	for _, j := range jobs {
		rel, err := filepath.Rel(root, j.In)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.ToSlash(rel))
	}
	return got
}

// Entries are relative to the list, so a list means the same thing from any
// directory; comments, whole-line or trailing, are how a list keeps what it
// does not want this time.
func TestListEntriesAreRelativeToTheList(t *testing.T) {
	root := tree(t, "gta3/a.mp3", "gta3/b.mp3", "talk/c.mp3")
	l := list(t, root,
		"# the episodes to transcribe",
		"gta3/a.mp3   # Chatterbox, 59:03",
		"# gta3/b.mp3 # not this time",
		"",
		"  talk/c.mp3  ",
	)

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	got := ins(t, root, jobs)
	if want := []string{"gta3/a.mp3", "talk/c.mp3"}; !slices.Equal(got, want) {
		t.Errorf("inputs = %v, want %v", got, want)
	}
}

// Asking for a list is asking for a batch: one entry left uncommented still
// gets its file beside it, not standard output.
func TestOneListedFileStillGetsItsFile(t *testing.T) {
	root := tree(t, "gta3/a.mp3")
	l := list(t, root, "gta3/a.mp3")

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	if want := filepath.Join(root, "gta3", "a.srt"); jobs[0].Out != want {
		t.Errorf("Out = %q, want %q", jobs[0].Out, want)
	}
}

// The same holds for a directory: it was asked for as a batch.
func TestOneFileInADirectoryStillGetsItsFile(t *testing.T) {
	root := tree(t, "a.mp3")

	jobs, err := Jobs(Request{Args: []string{root}, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Out != filepath.Join(root, "a.srt") {
		t.Errorf("jobs = %v, want a.mp3 -> a.srt beside it", jobs)
	}
}

// A glob chooses among files the way a directory does, by --ext, so "*" in a
// folder of episodes does not pick up their transcripts and covers.
func TestListGlobFiltersByExt(t *testing.T) {
	root := tree(t, "talk/a.mp3", "talk/a.srt", "talk/a.jpg", "talk/b.mp3")
	l := list(t, root, "talk/*")

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	got := ins(t, root, jobs)
	if want := []string{"talk/a.mp3", "talk/b.mp3"}; !slices.Equal(got, want) {
		t.Errorf("inputs = %v, want %v", got, want)
	}
}

// A name that exists is a name, even with a glob character in it.
func TestListTakesAnExistingNameLiterally(t *testing.T) {
	root := tree(t, "Live [1999].mp3")
	l := list(t, root, "Live [1999].mp3")

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
}

// A glob that matches nothing is said out loud; a missing name is an error
// that says which line of which list.
func TestListMisses(t *testing.T) {
	root := tree(t, "a.mp3")

	var said string
	report := func(format string, args ...any) { said = format }
	l := list(t, root, "nothing*.mp3")
	if _, err := Jobs(Request{FilesFrom: l, Exts: "mp3", Report: report}); err != nil {
		t.Fatal(err)
	}
	if said == "" {
		t.Error("said nothing about a pattern that matched no files")
	}

	l = list(t, root, "a.mp3", "gone.mp3")
	_, err := Jobs(Request{FilesFrom: l, Exts: "mp3"})
	if err == nil || !strings.Contains(err.Error(), "hear.list:2:") {
		t.Errorf("err = %v, want one naming hear.list:2", err)
	}
}

// Below -d a listed file keeps its place in the list's tree, so two lists'
// worth of a.mp3 in different folders do not collide.
func TestListLayoutBelowOutputDir(t *testing.T) {
	root := tree(t, "gta3/a.mp3", "talk/a.mp3")
	l := list(t, root, "gta3/a.mp3", "talk")
	out := t.TempDir()

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt", OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, j := range jobs {
		rel, _ := filepath.Rel(out, j.Out)
		got = append(got, filepath.ToSlash(rel))
	}
	if want := []string{"gta3/a.srt", "talk/a.srt"}; !slices.Equal(got, want) {
		t.Errorf("outputs = %v, want %v", got, want)
	}
}

// A file both named and listed is one job.
func TestListAndArgumentsDedupe(t *testing.T) {
	root := tree(t, "a.mp3", "b.mp3")
	l := list(t, root, "a.mp3", "b.mp3")

	jobs, err := Jobs(Request{
		Args:      []string{filepath.Join(root, "a.mp3")},
		FilesFrom: l, Exts: "mp3", OutExt: ".srt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := ins(t, root, jobs); !slices.Equal(got, []string{"a.mp3", "b.mp3"}) {
		t.Errorf("inputs = %v, want a.mp3 and b.mp3 once each", got)
	}
}

// A list with every line commented out is nothing to do, not standard input.
func TestEmptyListIsNothingToDo(t *testing.T) {
	root := tree(t, "a.mp3")
	l := list(t, root, "# a.mp3")

	jobs, err := Jobs(Request{FilesFrom: l, Exts: "mp3", OutExt: ".srt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Errorf("got %d jobs, want none", len(jobs))
	}
}

func TestUncomment(t *testing.T) {
	for in, want := range map[string]string{
		"a.mp3":              "a.mp3",
		"# a.mp3":            "",
		"a.mp3  # note":      "a.mp3",
		"track#2.mp3":        "track#2.mp3",
		"my show.mp3\r":      "my show.mp3",
		"\tb.mp3\t# 1:02:03": "b.mp3",
	} {
		if got := uncomment(in); got != want {
			t.Errorf("uncomment(%q) = %q, want %q", in, got, want)
		}
	}
}
