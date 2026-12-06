// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package pl

import "testing"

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
