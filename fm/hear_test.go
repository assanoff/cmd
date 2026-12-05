// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/assanoff/cmd/fm/internal/library"
)

// TestMain lets the test binary stand in for ai: run with FM_FAKE_AI set,
// it is the program fm hear starts.
func TestMain(m *testing.M) {
	if os.Getenv("FM_FAKE_AI") != "" {
		fakeAI(os.Args[1:])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAI does what ai hear -o does, writing one cue, and logs how it was
// called.
func fakeAI(args []string) {
	var out string
	for i, a := range args {
		if a == "-o" && i+1 < len(args) {
			out = args[i+1]
		}
	}
	if log := os.Getenv("FM_FAKE_AI_LOG"); log != "" {
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.WriteString(strings.Join(args, " ") + "\n")
			_ = f.Close()
		}
	}
	_ = os.WriteFile(out, []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n"), 0o644)
}

// fakeHear makes the library and an ai to transcribe it with, and returns
// a function reading back the ai calls made so far.
func fakeHear(t *testing.T) (root string, o *hearOpts, calls func() []string) {
	t.Helper()
	root = t.TempDir()
	for _, name := range []string{"K_Chat", "WCTR", "Flash_FM"} {
		mustWrite(t, filepath.Join(root, "talk", name+".mp3"), fakeMP3())
	}
	mustWrite(t, filepath.Join(root, "talk", library.ShowConfig), []byte("LANGUAGE=en-us\n"))
	mustWrite(t, filepath.Join(root, "talk", library.HearList),
		[]byte("# Flash_FM  # music\nK_Chat  # GTA IV\nWCTR.mp3\nNope\n"))
	mustWrite(t, filepath.Join(root, "music", "Flash_FM.mp3"), fakeMP3())

	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("FM_FAKE_AI", "1")
	t.Setenv("FM_FAKE_AI_LOG", log)
	o = &hearOpts{ai: os.Args[0], sw: switches{quiet: true}}
	calls = func() []string {
		b, _ := os.ReadFile(log)
		return strings.Fields(strings.ReplaceAll(string(b), "\n", " | "))
	}
	return root, o, calls
}

func run(t *testing.T, o *hearOpts, args ...string) {
	t.Helper()
	jobs, err := hearJobs(args, &o.sw)
	if err != nil {
		t.Fatal(err)
	}
	if err := hear(context.Background(), jobs, o); err != nil {
		t.Fatal(err)
	}
}

func TestHearIsIdempotent(t *testing.T) {
	root, o, calls := fakeHear(t)
	talk := filepath.Join(root, "talk")

	dry := *o
	dry.sw.dry = true
	run(t, &dry, root)
	if len(calls()) != 0 || exists(filepath.Join(talk, "K_Chat.srt")) {
		t.Fatal("-n transcribed")
	}

	// Only what fm.hear marks; the commented-out episode and the show
	// without a list are left alone.
	run(t, o, root)
	for name, want := range map[string]bool{
		"talk/K_Chat.srt": true, "talk/WCTR.srt": true,
		"talk/Flash_FM.srt": false, "music/Flash_FM.srt": false,
	} {
		if got := exists(filepath.Join(root, filepath.FromSlash(name))); got != want {
			t.Errorf("%s written: %v, want %v", name, got, want)
		}
	}
	got := calls()
	if !slices.Contains(got, "-l") || !slices.Contains(got, "en") || !slices.Contains(got, "--") {
		t.Errorf("ai was called as %q, want -l en and -- before the file", got)
	}
	if left, _ := filepath.Glob(filepath.Join(talk, ".*.part")); len(left) != 0 {
		t.Errorf("left behind %q", left)
	}

	old := time.Now().Add(-time.Hour)
	srt := filepath.Join(talk, "K_Chat.srt")
	if err := os.Chtimes(srt, old, old); err != nil {
		t.Fatal(err)
	}
	n := len(calls())
	run(t, o, root)
	if len(calls()) != n || !modTime(t, srt).Equal(old) {
		t.Error("a second run transcribed again")
	}

	// A file named on the command line goes whatever the list says.
	run(t, o, filepath.Join(talk, "Flash_FM.mp3"))
	if !exists(filepath.Join(talk, "Flash_FM.srt")) {
		t.Error("a named file was not transcribed")
	}

	force := *o
	force.sw.force = true
	run(t, &force, talk)
	if modTime(t, srt).Equal(old) {
		t.Error("-f did not transcribe again")
	}
}

func TestInitKeepsMarks(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "talk")
	mustWrite(t, filepath.Join(show, "K_Chat.mp3"), fakeMP3())
	mustWrite(t, filepath.Join(show, "K_Chat.pl"), []byte("GTA IV — K Chat\n"))
	conf := filepath.Join(show, library.ShowConfig)
	list := filepath.Join(show, library.HearList)
	sw := switches{quiet: true}
	initRoot := func(sw switches) {
		t.Helper()
		lib, err := library.Open(root, library.Config{})
		if err != nil {
			t.Fatal(err)
		}
		s, err := lib.Show("talk")
		if err != nil {
			t.Fatal(err)
		}
		if err := initShow(s, &sw); err != nil {
			t.Fatal(err)
		}
	}

	initRoot(switches{dry: true, quiet: true})
	if exists(conf) || exists(list) {
		t.Fatal("-n wrote a template")
	}

	initRoot(sw)
	text, _ := os.ReadFile(list)
	if !strings.Contains(string(text), "# K_Chat  # GTA IV — K Chat, 0:10\n") {
		t.Fatalf("fm.hear:\n%s", text)
	}
	c, _ := os.ReadFile(conf)
	if !strings.Contains(string(c), "# TITLE=talk\n") || !strings.Contains(string(c), "# ORDER=newest\n") {
		t.Fatalf("fm.conf:\n%s", c)
	}
	// The template changes nothing about the show.
	lib, _ := library.Open(root, library.Config{})
	if s, _ := lib.Show("talk"); s.Settings.Title != "talk" || s.Settings.Speech != "" {
		t.Errorf("a fresh fm.conf set %+v", s.Settings)
	}

	// Marked by hand, then a new episode: the mark stays, the episode is added.
	marked := strings.Replace(string(text), "# K_Chat", "K_Chat", 1)
	mustWrite(t, list, []byte(marked))
	mustWrite(t, conf, []byte("TITLE=Talk\n"))
	mustWrite(t, filepath.Join(show, "WCTR.mp3"), fakeMP3())
	initRoot(sw)
	now, _ := os.ReadFile(list)
	if !strings.HasPrefix(string(now), marked) || !strings.HasSuffix(string(now), "# WCTR  # 0:10\n") {
		t.Errorf("fm.hear after a new episode:\n%s", now)
	}
	if c, _ := os.ReadFile(conf); string(c) != "TITLE=Talk\n" {
		t.Errorf("an existing fm.conf was rewritten:\n%s", c)
	}

	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(list, old, old)
	initRoot(sw)
	if !modTime(t, list).Equal(old) {
		t.Error("a list naming every episode was written again")
	}
}
