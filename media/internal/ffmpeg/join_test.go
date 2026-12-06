// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"strings"
	"testing"
	"time"
)

func TestCopyable(t *testing.T) {
	mp3 := Track{Codec: "mp3", Rate: 44100, Channels: 2}
	aac := Track{Codec: "aac", Rate: 44100, Channels: 2}
	mono := Track{Codec: "mp3", Rate: 44100, Channels: 1}
	slow := Track{Codec: "mp3", Rate: 22050, Channels: 2}
	for _, c := range []struct {
		tracks []Track
		dest   string
		want   bool
	}{
		{[]Track{mp3, mp3}, "set.mp3", true},
		{[]Track{mp3, mp3}, "SET.MP3", true},
		{[]Track{aac, aac}, "set.m4a", true},
		// The container does not take the codec.
		{[]Track{aac, aac}, "set.mp3", false},
		{[]Track{mp3, aac}, "set.mp3", false},
		{[]Track{mp3, mono}, "set.mp3", false},
		{[]Track{mp3, slow}, "set.mp3", false},
		{[]Track{mp3}, "set.wav", false},
		{nil, "set.mp3", false},
	} {
		if got := Copyable(c.tracks, c.dest); got != c.want {
			t.Errorf("%v into %s: %v, want %v", c.tracks, c.dest, got, c.want)
		}
	}
}

// One mono track does not make a stereo set mono, and the sample rate is
// the one most tracks have.
func TestGraph(t *testing.T) {
	got := graph([]Track{
		{Rate: 44100, Channels: 1},
		{Rate: 48000, Channels: 2},
		{Rate: 48000, Channels: 2},
	})
	want := "[0:a][1:a][2:a]concat=n=3:v=0:a=1," +
		"aformat=sample_rates=48000:channel_layouts=stereo[a]"
	if got != want {
		t.Errorf("graph:\n%s\nwant\n%s", got, want)
	}
	if got := graph([]Track{{Rate: 96000, Channels: 1}}); !strings.Contains(got,
		"sample_rates=48000:channel_layouts=mono") {
		t.Errorf("a 96 kHz mono track: %s", got)
	}
}

// A quote in a name is closed, escaped and reopened, and every track's
// length is given.
func TestConcatList(t *testing.T) {
	got := string(concatList([]Track{
		{Path: "/sets/Barry Can't Swim.mp3", Coded: 10344312 * time.Microsecond},
	}))
	if !strings.Contains(got, `Barry Can'\''t Swim.mp3'`+"\nduration 10.344312\n") {
		t.Errorf("list:\n%s", got)
	}
}
