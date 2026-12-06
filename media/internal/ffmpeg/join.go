// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Track is one input of a Join, as ffprobe sees it.
type Track struct {
	Path string
	// Duration is how long the track plays alone: the decoder trims the
	// encoder's padding at both ends.
	Duration time.Duration
	// Coded is how long it lasts inside a stream copy, the sum of its
	// packets: joined without decoding, the padding stays in at every join,
	// 30 to 50 ms each, a second or two by the end of a long set. Zero until
	// CodedLength fills it in.
	Coded          time.Duration
	Artist, Title  string // its tags, empty where it has none
	Codec          string
	Rate, Channels int
}

// Length is how long t lasts inside a Join: its packets when copied, its
// played length when encoded again.
func (t Track) Length(copied bool) time.Duration {
	if copied {
		return t.Coded
	}
	return t.Duration
}

// ProbeTrack reads what a Join needs of the audio file at path, but for its
// packets: those take a read of the whole file, and only a copy needs them.
func ProbeTrack(path string) (Track, error) {
	out, err := run("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-print_format", "json", "-show_entries",
		"format=duration:format_tags:stream=codec_name,sample_rate,channels:stream_tags",
		path)
	if err != nil {
		return Track{}, err
	}
	var doc struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Codec    string            `json:"codec_name"`
			Rate     string            `json:"sample_rate"`
			Channels int               `json:"channels"`
			Tags     map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return Track{}, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	if len(doc.Streams) == 0 {
		return Track{}, fmt.Errorf("%s has no sound", filepath.Base(path))
	}
	s := doc.Streams[0]
	t := Track{
		Path:     path,
		Duration: seconds(doc.Format.Duration),
		Codec:    s.Codec,
		Channels: s.Channels,
		// Ogg and Opus keep their tags on the stream rather than the file.
		Artist: cmp.Or(tag(doc.Format.Tags, "artist"), tag(s.Tags, "artist")),
		Title:  cmp.Or(tag(doc.Format.Tags, "title"), tag(s.Tags, "title")),
	}
	t.Rate, _ = strconv.Atoi(s.Rate)
	if t.Duration <= 0 {
		return t, fmt.Errorf("cannot read the duration of %s", filepath.Base(path))
	}
	return t, nil
}

// CodedLength sums the packets of the sound of the file at path: the length
// it has inside a stream copy.
func CodedLength(path string) (time.Duration, error) {
	out, err := run("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "packet=duration_time", "-of", "csv=p=0", path)
	if err != nil {
		return 0, err
	}
	var sum float64
	n := 0
	for line := range strings.Lines(string(out)) {
		// The first packet and the last carry side data after a comma: the
		// padding the decoder is to skip.
		field, _, _ := strings.Cut(line, ",")
		if v, err := strconv.ParseFloat(strings.TrimSpace(field), 64); err == nil {
			sum += v
			n++
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("cannot read the packets of %s", filepath.Base(path))
	}
	return time.Duration(sum * float64(time.Second)), nil
}

// copyable are the codecs a stream copy puts into a file, by its extension.
// A lossless file is left out: encoding it again loses nothing.
var copyable = map[string]string{".mp3": "mp3", ".m4a": "aac"}

// Copyable reports whether tracks join into dest by stream copy: they share
// a codec, a sample rate and a number of channels, and dest's container
// takes that codec. Copied otherwise, the frames of one track would be read
// with the settings of another.
func Copyable(tracks []Track, dest string) bool {
	codec, ok := copyable[strings.ToLower(filepath.Ext(dest))]
	if !ok || len(tracks) == 0 {
		return false
	}
	first := tracks[0]
	for _, t := range tracks {
		if t.Codec != codec || t.Rate != first.Rate || t.Channels != first.Channels {
			return false
		}
	}
	return true
}

// Join writes tracks one after another into dest, with chapters, a title
// and a cover, in one pass. Copied, their frames go in untouched. Otherwise
// they are decoded and encoded again: an MP3 at VBR quality 2, as ToMP3
// writes, and anything else in the default codec of its container.
//
// The mix carries no tags of its tracks, only the title given: the first
// track's artist and title would otherwise stand for the whole of it.
func Join(dest string, tracks []Track, copied bool, chs []Chapter, o Options) error {
	var total time.Duration
	for _, t := range tracks {
		total += t.Length(copied)
	}
	meta, err := tempFile("media-chapters-*.txt", Metadata(chs, total))
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(meta) }()

	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	inputs := 1
	if copied {
		list, err := tempFile("media-concat-*.txt", concatList(tracks))
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(list) }()
		args = append(args, "-f", "concat", "-safe", "0", "-i", list)
	} else {
		for _, t := range tracks {
			args = append(args, "-i", t.Path)
		}
		inputs = len(tracks)
	}
	args = append(args, "-i", meta)
	if o.Cover != "" {
		args = append(args, "-i", o.Cover)
	}

	if copied {
		args = append(args, "-map", "0:a", "-c:a", "copy")
	} else {
		args = append(args, "-filter_complex", graph(tracks), "-map", "[a]")
		if strings.EqualFold(filepath.Ext(dest), ".mp3") {
			args = append(args, "-c:a", "libmp3lame", "-q:a", "2")
		}
	}
	// The tags come from the chapters file, which holds none: "-map_metadata
	// -1" would drop the chapters' titles along with the tracks' tags.
	chapters := strconv.Itoa(inputs)
	args = append(args, "-map_metadata", chapters, "-map_chapters", chapters)
	if o.Cover != "" {
		args = append(args, coverArgs(inputs+1)...)
	}
	if o.Title != "" {
		args = append(args, "-metadata", "title="+o.Title)
	}
	_, err = run("ffmpeg", append(args, tail(dest)...)...)
	return err
}

// concatList is the list the concat demuxer reads. Each track's length is
// written into it: left to itself, the demuxer starts a track where the one
// before it ends playing, inside that one's padding, and complains of every
// join.
//
// Paths are absolute, since the demuxer finds a relative one beside the
// list, and written with forward slashes, which Windows takes as well: in
// the list a backslash is an escape. A quote in a name is written the way a
// shell writes one inside quotes: the quotes closed, the quote escaped, the
// quotes reopened.
func concatList(tracks []Track) []byte {
	var b strings.Builder
	for _, t := range tracks {
		path := t.Path
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		path = strings.ReplaceAll(filepath.ToSlash(path), "'", `'\''`)
		fmt.Fprintf(&b, "file '%s'\nduration %s\n", path,
			strconv.FormatFloat(t.Coded.Seconds(), 'f', 6, 64))
	}
	return []byte(b.String())
}

// graph joins the tracks' sound with the concat filter, which takes tracks
// of any codec and converts each to the one format it puts out. That format
// is pinned here: left to itself, the filter takes the first track's, and a
// set that opens with a mono track would come out mono. It is stereo when
// any track is, at the sample rate most tracks have.
func graph(tracks []Track) string {
	var b strings.Builder
	layout := "mono"
	rates := map[int]int{}
	for i, t := range tracks {
		fmt.Fprintf(&b, "[%d:a]", i)
		if t.Channels > 1 {
			layout = "stereo"
		}
		rates[t.Rate]++
	}
	rate := 44100
	for r, n := range rates {
		if r > 0 && (n > rates[rate] || n == rates[rate] && r > rate) {
			rate = r
		}
	}
	// MP3 goes no higher than 48 kHz.
	rate = min(rate, 48000)
	fmt.Fprintf(&b, "concat=n=%d:v=0:a=1,aformat=sample_rates=%d:channel_layouts=%s[a]",
		len(tracks), rate, layout)
	return b.String()
}
