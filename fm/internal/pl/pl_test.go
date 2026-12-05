// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package pl

import (
	"testing"
	"time"
)

func sec(s int) time.Duration { return time.Duration(s) * time.Second }

func TestParsePLOldPreamble(t *testing.T) {
	doc := ParsePL("Late Set 12\n\nRecorded live at 21:30\n\n" +
		"1. 0:00:00 Trouble Funk - Pump Me Up\n" +
		"2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx\n")
	if doc.Title != "Late Set 12" {
		t.Errorf("title = %q", doc.Title)
	}
	if doc.Description != "Recorded live at 21:30" {
		t.Errorf("description = %q; a trailing time must not make a chapter",
			doc.Description)
	}
	want := []Chapter{
		{Start: 0, Title: "Trouble Funk — Pump Me Up"},
		{
			Start: sec(275), Title: "Davy DMX — One for the Treble",
			URL: "https://example.com/dmx",
		},
	}
	if len(doc.Chapters) != len(want) {
		t.Fatalf("chapters = %+v", doc.Chapters)
	}
	for i := range want {
		if doc.Chapters[i] != want[i] {
			t.Errorf("chapter %d = %+v, want %+v", i, doc.Chapters[i], want[i])
		}
	}
}

// The trap of the positional format: without the blank lines, the first
// chapters were read as the description. Here they are chapters.
func TestParsePLWithoutBlankLines(t *testing.T) {
	bom := string(rune(0xFEFF))
	doc := ParsePL(bom + "Title\r\n00:00:00 A — B\r\n00:03:10 C — D\r\n")
	if doc.Title != "Title" || doc.Description != "" || len(doc.Chapters) != 2 {
		t.Fatalf("got %+v", doc)
	}
	if doc.Chapters[1].Start != sec(190) {
		t.Errorf("start = %v", doc.Chapters[1].Start)
	}
}

func TestParsePLDescriptionParagraphs(t *testing.T) {
	doc := ParsePL("T\n\n\nFirst line\nsecond line\n\n\nNext paragraph\n\n1. 1:00 X\n")
	want := "First line\nsecond line\n\nNext paragraph"
	if doc.Description != want {
		t.Errorf("description = %q, want %q", doc.Description, want)
	}
}

func TestParseFreeText(t *testing.T) {
	text := `Thanks for watching! Tracklist:
0:00 Intro
[1:02:14] Artist – Track (Remix)
Artist - Track 7:45
3) 12:30 Someone - Something https://youtu.be/x
Visit https://example.com at 10:00 sharp?
`
	got := Parse(text)
	want := []Chapter{
		{Start: 0, Title: "Intro"},
		{Start: sec(3734), Title: "Artist – Track (Remix)"},
		{Start: sec(465), Title: "Artist - Track"},
		{Start: sec(750), Title: "Someone — Something", URL: "https://youtu.be/x"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseRejectsImpossibleTimes(t *testing.T) {
	if got := Parse("1:75:00 nope\n99:99 nope"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestOrder(t *testing.T) {
	kept, dropped := Order([]Chapter{
		{Start: sec(60), Title: "b"},
		{Start: 0, Title: "a"},
		{Start: sec(60), Title: "dup"},
	})
	if len(kept) != 2 || kept[0].Title != "a" || kept[1].Title != "b" {
		t.Errorf("kept = %+v", kept)
	}
	if len(dropped) != 1 || dropped[0].Title != "dup" {
		t.Errorf("dropped = %+v", dropped)
	}
}

func TestFormatRoundTrip(t *testing.T) {
	doc := Doc{
		Title:       "Mix",
		Description: "Two tracks",
		Chapters: []Chapter{
			{Start: 0, Title: "A — B"},
			{Start: sec(3725), Title: "C — D", URL: "https://x.y/z"},
		},
	}
	got := ParsePL(string(Format(doc)))
	if got.Title != doc.Title || got.Description != doc.Description ||
		len(got.Chapters) != 2 || got.Chapters[1] != doc.Chapters[1] {
		t.Errorf("round trip: got %+v", got)
	}
	if s := string(Format(doc)); s[:len("Mix\n\nTwo tracks\n\n1. 0:00:00")] !=
		"Mix\n\nTwo tracks\n\n1. 0:00:00" {
		t.Errorf("format = %q", s)
	}
}
