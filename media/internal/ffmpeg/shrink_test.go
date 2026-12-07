// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"strings"
	"testing"
)

func TestScaled(t *testing.T) {
	for _, c := range []struct {
		w, h, height, wantW, wantH int
	}{
		{1920, 1080, 720, 1280, 720},
		{1918, 1080, 720, 1278, 720},
		{1440, 1080, 720, 960, 720},
		// Fewer lines than asked for: kept, but made even.
		{704, 400, 720, 704, 400},
		{853, 479, 720, 852, 478},
		// Portrait: the lines are what is limited.
		{1080, 1920, 720, 406, 720},
	} {
		if w, h := (Video{Width: c.w, Height: c.h}).scaled(c.height); w != c.wantW || h != c.wantH {
			t.Errorf("%dx%d to %d lines: %dx%d, want %dx%d",
				c.w, c.h, c.height, w, h, c.wantW, c.wantH)
		}
	}
}

func TestSmall(t *testing.T) {
	for _, c := range []struct {
		v    Video
		want bool
	}{
		{Video{Codec: "hevc", Height: 720}, true},
		{Video{Codec: "av1", Height: 480}, true},
		{Video{Codec: "hevc", Height: 1080}, false},
		{Video{Codec: "h264", Height: 360}, false},
	} {
		if got := c.v.Small(720); got != c.want {
			t.Errorf("%+v: %v", c.v, got)
		}
	}
}

func TestRate(t *testing.T) {
	for s, want := range map[string]float64{"30000/1001": 29.97, "25/1": 25, "0/0": 0, "": 0} {
		if got := rate(s); got < want-0.01 || got > want+0.01 {
			t.Errorf("rate(%q) = %v, want %v", s, got, want)
		}
	}
}

// On the hardware path the frames are scaled where they are; in software
// with scale. Faster than 30 frames a second is brought down to it, more
// than two channels to two, and text subtitles go along as mov_text.
func TestShrinkArgs(t *testing.T) {
	v := Video{
		Index: 1, Codec: "h264", Width: 1920, Height: 1080, FPS: 59.94,
		Channels: 6, Subtitles: []int{3},
	}
	qsv := hardware[0]
	for _, c := range []struct {
		hw   bool
		want []string
		not  []string
	}{
		{true, []string{
			"-hwaccel qsv -hwaccel_output_format qsv -i in.mkv",
			"-map 0:1 -map 0:a? -map 0:3", "-vf fps=30,scale_qsv=w=1280:h=720",
			"-ac 2", "-c:s mov_text", "-tag:v hvc1", "+faststart out.mp4",
		}, nil},
		{false, []string{"-vf fps=30,scale=w=1280:h=720"}, []string{"-hwaccel"}},
	} {
		line := strings.Join(shrinkArgs("in.mkv", "out.mp4", v, 720, qsv, c.hw), " ")
		for _, w := range c.want {
			if !strings.Contains(line, w) {
				t.Errorf("hw %v: no %q in %s", c.hw, w, line)
			}
		}
		for _, n := range c.not {
			if strings.Contains(line, n) {
				t.Errorf("hw %v: %q in %s", c.hw, n, line)
			}
		}
	}
	// Nothing to scale and no faster than 30: no filter at all.
	small := Video{Index: 0, Codec: "mpeg4", Width: 704, Height: 400, FPS: 23.976, Channels: 2}
	if line := strings.Join(shrinkArgs("a", "b", small, 720, software, false), " "); strings.Contains(line, "-vf") ||
		strings.Contains(line, "-ac") {
		t.Errorf("a small video: %s", line)
	}
}
