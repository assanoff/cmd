// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Video is what Shrink needs to know of a video file.
type Video struct {
	Index         int // the video stream: the first that is not a cover picture
	Codec         string
	Width, Height int
	FPS           float64
	Channels      int   // the most of any audio stream
	Subtitles     []int // the text subtitle streams, which an MP4 keeps as mov_text
	Size          int64
}

// textSubtitles are the subtitle codecs an MP4 can take in as text. A
// picture subtitle, a DVD's or a Blu-ray's, it cannot, and it is left out.
var textSubtitles = []string{"subrip", "ass", "ssa", "mov_text", "webvtt", "text"}

// ProbeVideo reads what Shrink needs of the video file at path.
func ProbeVideo(path string) (Video, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Video{}, err
	}
	out, err := run("ffprobe", "-v", "error", "-print_format", "json", "-show_entries",
		"stream=index,codec_type,codec_name,width,height,avg_frame_rate,r_frame_rate,"+
			"channels:stream_disposition=attached_pic", path)
	if err != nil {
		return Video{}, err
	}
	var doc struct {
		Streams []struct {
			Index       int            `json:"index"`
			Type        string         `json:"codec_type"`
			Codec       string         `json:"codec_name"`
			Width       int            `json:"width"`
			Height      int            `json:"height"`
			AvgRate     string         `json:"avg_frame_rate"`
			Rate        string         `json:"r_frame_rate"`
			Channels    int            `json:"channels"`
			Disposition map[string]int `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return Video{}, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	v := Video{Index: -1, Size: fi.Size()}
	for _, s := range doc.Streams {
		switch {
		case s.Type == "video" && v.Index < 0 && s.Disposition["attached_pic"] == 0:
			v.Index, v.Codec, v.Width, v.Height = s.Index, s.Codec, s.Width, s.Height
			v.FPS = rate(s.AvgRate)
			if v.FPS == 0 {
				v.FPS = rate(s.Rate)
			}
		case s.Type == "audio":
			v.Channels = max(v.Channels, s.Channels)
		case s.Type == "subtitle" && slices.Contains(textSubtitles, s.Codec):
			v.Subtitles = append(v.Subtitles, s.Index)
		}
	}
	if v.Index < 0 || v.Height <= 0 {
		return v, fmt.Errorf("%s has no video", filepath.Base(path))
	}
	return v, nil
}

// rate reads a frame rate ffprobe writes as a fraction, "30000/1001".
func rate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if !ok || err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return n / d
}

// Small reports whether v is in a codec as compact as HEVC already, and no
// taller than height: encoding it again would cost quality and save little.
func (v Video) Small(height int) bool {
	return (v.Codec == "hevc" || v.Codec == "av1") && v.Height <= height
}

// scaled is the size v is written in: no taller than height, the width
// following, and both even, which the encoders want.
func (v Video) scaled(height int) (w, h int) {
	w, h = v.Width, v.Height
	if h > height {
		w, h = (v.Width*height/v.Height+1)&^1, height
	}
	return w &^ 1, h &^ 1
}

// encoder is a way to write HEVC: an ffmpeg encoder, and the settings that
// make it about as good as libx265 at CRF 28. On a 1080p H.264 lecture, Intel
// Quick Sync at global quality 25 writes a twelfth of the source at 720p,
// VMAF 84, in a sixteenth of its running time; libx265 matches it at an
// eighth of the speed.
type encoder struct {
	name string
	args []string
	// hwaccel decodes into frames the encoder takes as they are, and scale
	// scales them there; "" when the frames go through memory.
	hwaccel, scale string
	// decodes are the codecs hwaccel decodes.
	decodes []string
}

// hardware are the encoders tried, in order; software is the one that is
// always there.
var (
	hardware = []encoder{
		{
			name: "hevc_qsv", args: []string{"-global_quality", "25", "-preset", "veryfast"},
			hwaccel: "qsv", scale: "scale_qsv",
			decodes: []string{"h264", "hevc", "vp9", "av1", "mpeg2video"},
		},
		{name: "hevc_nvenc", args: []string{"-preset", "p5", "-rc", "vbr", "-cq", "28", "-b:v", "0"}},
		{name: "hevc_videotoolbox", args: []string{"-q:v", "60"}},
	}
	software = encoder{
		name: "libx265",
		args: []string{"-crf", "28", "-preset", "fast", "-x265-params", "log-level=error"},
	}
)

var (
	pickOnce sync.Once
	picked   []encoder
)

// encoders are the ones to try on this machine, best first: the first
// hardware encoder that works, then libx265. A hardware encoder is listed by
// any build of ffmpeg, so each is asked to encode a frame before it counts.
func encoders() []encoder {
	pickOnce.Do(func() {
		for _, e := range hardware {
			_, err := run("ffmpeg", "-hide_banner", "-loglevel", "error",
				"-f", "lavfi", "-i", "color=s=256x144:d=0.1", "-frames:v", "1",
				"-c:v", e.name, "-f", "null", "-")
			if err == nil {
				picked = append(picked, e)
				break
			}
		}
		picked = append(picked, software)
	})
	return picked
}

// Shrink writes the video at src into dest, an MP4: HEVC no taller than
// height lines and no faster than 30 frames a second, its sound AAC at 96
// kbit/s and in stereo at most, its text subtitles, chapters and tags kept.
// It returns the name of the encoder that wrote it.
//
// The hardware encoder goes first, decoding on the hardware too where it
// can, which keeps the frames off the processor and is three times as fast;
// a codec that path does not take fails at once, and is decoded in software
// instead. libx265 is the last resort.
func Shrink(src, dest string, v Video, height int) (string, error) {
	var failed []string
	for _, e := range encoders() {
		ways := []bool{false}
		if e.hwaccel != "" && slices.Contains(e.decodes, v.Codec) {
			ways = []bool{true, false}
		}
		for _, hw := range ways {
			_, err := run("ffmpeg", shrinkArgs(src, dest, v, height, e, hw)...)
			if err == nil {
				return e.name, nil
			}
			failed = append(failed, fmt.Sprintf("%s: %v", e.name, err))
		}
	}
	return "", fmt.Errorf("%s", strings.Join(failed, "; "))
}

func shrinkArgs(src, dest string, v Video, height int, e encoder, hw bool) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	if hw {
		args = append(args, "-hwaccel", e.hwaccel, "-hwaccel_output_format", e.hwaccel)
	}
	args = append(args, "-i", src, "-map", "0:"+strconv.Itoa(v.Index), "-map", "0:a?")
	for _, s := range v.Subtitles {
		args = append(args, "-map", "0:"+strconv.Itoa(s))
	}
	var filters []string
	if v.FPS > 30.5 {
		filters = append(filters, "fps=30")
	}
	if w, h := v.scaled(height); w != v.Width || h != v.Height {
		scale := "scale"
		if hw {
			scale = e.scale
		}
		filters = append(filters, fmt.Sprintf("%s=w=%d:h=%d", scale, w, h))
	}
	if len(filters) > 0 {
		args = append(args, "-vf", strings.Join(filters, ","))
	}
	args = append(append(args, "-c:v", e.name), e.args...)
	// hvc1 rather than hev1 is the tag Apple's players look for.
	args = append(args, "-tag:v", "hvc1", "-c:a", "aac", "-b:a", "96k")
	if v.Channels > 2 {
		args = append(args, "-ac", "2")
	}
	if len(v.Subtitles) > 0 {
		args = append(args, "-c:s", "mov_text")
	}
	// faststart puts the index first, so a browser plays it while loading.
	return append(args, "-movflags", "+faststart", dest)
}
