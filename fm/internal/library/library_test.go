// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package library

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// mp3 is ten seconds of silence-shaped frames: MPEG-1 layer III, 128 kbit/s,
// 44.1 kHz, so 384 frames of 417 bytes.
func fakeMP3() []byte {
	f := make([]byte, 417)
	copy(f, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(f, 384)
}

func write(t *testing.T, path string, data []byte, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !mod.IsZero() {
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
}

func TestShelf(t *testing.T) {
	root := t.TempDir()
	day := time.Date(2026, 3, 19, 12, 0, 0, 0, time.UTC)
	write(t, filepath.Join(root, "vc", "Old.mp3"), fakeMP3(), day)
	write(t, filepath.Join(root, "vc", "New.mp3"), fakeMP3(), day.Add(time.Hour))
	write(t, filepath.Join(root, "vc", "New.pl"),
		[]byte("New Episode\n\nAbout it.\n\n1. 0:00:00 A - B\n2. 0:00:04 C — D\n"), time.Time{})
	write(t, filepath.Join(root, "vc", "New.srt"), []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), time.Time{})
	write(t, filepath.Join(root, "vc", "New.txt"), []byte("hi"), time.Time{})
	write(t, filepath.Join(root, "vc", "cover.jpg"), []byte("jpg"), time.Time{})
	write(t, filepath.Join(root, "vc", "fm.conf"), []byte("TITLE=Vice City\nORDER=newest\n"), time.Time{})
	write(t, filepath.Join(root, "_tracks", "x.mp3"), fakeMP3(), time.Time{})
	write(t, filepath.Join(root, "empty", "notes.txt"), []byte("x"), time.Time{})

	lib, err := Open(root, Config{})
	if err != nil {
		t.Fatal(err)
	}
	shows, err := lib.Shows()
	if err != nil {
		t.Fatal(err)
	}
	if len(shows) != 1 {
		t.Fatalf("shows = %d, want 1: _tracks is parked and empty has no audio", len(shows))
	}
	s := shows[0]
	if s.Name != "vc" || s.Settings.Title != "Vice City" || s.Cover != "cover.jpg" {
		t.Errorf("show = %+v", s)
	}
	if len(s.Episodes) != 2 || s.Episodes[0].Base != "New" {
		t.Fatalf("episodes not newest first: %+v", s.Episodes)
	}
	e := s.Episodes[0]
	if e.Title != "New Episode" || e.Description != "About it." {
		t.Errorf("episode = %+v", e)
	}
	if d := e.Duration.Round(time.Second); d != 10*time.Second {
		t.Errorf("duration = %v", e.Duration)
	}
	if len(e.Chapters) != 2 || e.Chapters[0].Title != "A — B" ||
		e.Chapters[0].End != 4*time.Second || e.Chapters[1].End != e.Duration {
		t.Errorf("chapters = %+v", e.Chapters)
	}
	if tr, ok := e.Timed(); !ok || tr.File != "New.srt" || len(e.Transcripts) != 2 {
		t.Errorf("transcripts = %+v", e.Transcripts)
	}
	if old := s.Episodes[1]; old.Title != "Old" || len(old.Chapters) != 0 {
		t.Errorf("an episode without a .pl = %+v", old)
	}
}

func TestShowIsReadAgainOnlyWhenItChanges(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a", "One.mp3"), fakeMP3(), time.Time{})
	lib, err := Open(root, Config{})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := lib.Show("a")
	again, _ := lib.Show("a")
	if first != again {
		t.Error("an unchanged show was read again")
	}
	write(t, filepath.Join(root, "a", "One.pl"), []byte("Renamed\n"), time.Time{})
	changed, _ := lib.Show("a")
	if changed == first || changed.Episodes[0].Title != "Renamed" {
		t.Error("a change was not picked up")
	}
}

func TestShowLookupRejectsPaths(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a", "One.mp3"), fakeMP3(), time.Time{})
	lib, _ := Open(root, Config{})
	for _, name := range []string{"", "..", "../a", `a\..`, ".git", "_x", "missing"} {
		if _, err := lib.Show(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Show(%q) err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestSingleShowRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "mixes")
	write(t, filepath.Join(root, "Set.mp3"), fakeMP3(), time.Time{})
	lib, _ := Open(root, Config{})
	shows, err := lib.Shows()
	if err != nil || len(shows) != 1 || shows[0].Name != "mixes" {
		t.Fatalf("shows = %+v, %v", shows, err)
	}
	if _, err := lib.Show("mixes"); err != nil {
		t.Error(err)
	}
}

func TestConfigPrecedence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("FM_PORT", "4000")
	c := LoadConfig()
	if c.Port() != "4000" {
		t.Errorf("port = %s, want the environment's", c.Port())
	}
	if c.With("PORT", "5000").Port() != "5000" {
		t.Error("a flag does not outrank the environment")
	}
	if c.With("BASE_URL", "http://x:1/").BaseURL() != "http://x:1" {
		t.Error("BASE_URL is not trimmed")
	}
	if NormalizePrefix(" radio/ ") != "/radio" || NormalizePrefix("/") != "" {
		t.Error("prefix not normalized")
	}
}
