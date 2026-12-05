// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package srt

import (
	"slices"
	"testing"
	"time"
)

func TestParseSubRip(t *testing.T) {
	text := "1\r\n00:00:01,500 --> 00:00:04,000\r\nПривет,\r\nмир\r\n\r\n" +
		"2\r\n00:01:02,000 --> 00:01:05,250\r\nвторая\r\n"

	want := []Cue{
		{1500 * time.Millisecond, 4 * time.Second, "Привет, мир"},
		{62 * time.Second, 65250 * time.Millisecond, "вторая"},
	}
	if got := Parse(text); !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseWebVTT(t *testing.T) {
	text := "WEBVTT\n\nNOTE made by hand\n\n" +
		"intro\n00:01.5 --> 00:04.000 align:start\nhello\n\n" +
		"01:00:00.000 --> 01:00:02.000\nlate\n"

	want := []Cue{
		{1500 * time.Millisecond, 4 * time.Second, "hello"},
		{time.Hour, time.Hour + 2*time.Second, "late"},
	}
	if got := Parse(text); !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseSkipsBrokenTimes(t *testing.T) {
	text := "1\n00:00:xx,000 --> 00:00:04,000\nbad\n\n2\n00:00:05,000 --> 00:00:06,000\ngood\n"
	got := Parse(text)
	if len(got) != 1 || got[0].Text != "good" {
		t.Errorf("got %+v, want only the good cue", got)
	}
}
