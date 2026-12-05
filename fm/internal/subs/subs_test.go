// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package subs

import (
	"testing"
	"time"
)

func TestSRT(t *testing.T) {
	cues := Parse("1\r\n00:00:00,000 --> 00:00:02,500\r\nHello\r\nthere\r\n\r\n" +
		"2\r\n01:02:03,040 --> 01:02:04,000\r\n<i>Bye</i>\r\n\r\n" +
		"3\r\n00:00:05,000 --> 00:00:06,000\r\n\r\n")
	want := []Cue{
		{0, 2500 * time.Millisecond, "Hello there"},
		{
			time.Hour + 2*time.Minute + 3*time.Second + 40*time.Millisecond,
			time.Hour + 2*time.Minute + 4*time.Second, "Bye",
		},
	}
	if len(cues) != len(want) {
		t.Fatalf("got %+v", cues)
	}
	for i := range want {
		if cues[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, cues[i], want[i])
		}
	}
}

func TestVTT(t *testing.T) {
	cues := Parse("WEBVTT\n\nNOTE a comment\n\n" +
		"intro\n00:01.5 --> 00:03.000 align:start\n<v Anna>Hi</v>\n")
	if len(cues) != 1 || cues[0].Start != 1500*time.Millisecond ||
		cues[0].Text != "Hi" {
		t.Errorf("got %+v", cues)
	}
}
