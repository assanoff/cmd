// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package pl

import "testing"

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

// The prose of a description stays, paragraphs and all; its tracklist goes.
func TestProse(t *testing.T) {
	text := "Recorded live at 21:30.\n\nTracklist:\n0:00 Intro\n1. 04:31 Artist — Track\n" +
		"Artist - Track 7:45\n\n\nThanks to everyone\nhttps://example.com\n"
	want := "Recorded live at 21:30.\n\nTracklist:\n\nThanks to everyone\nhttps://example.com"
	if got := Prose(text); got != want {
		t.Errorf("Prose:\n%q\nwant\n%q", got, want)
	}
}
