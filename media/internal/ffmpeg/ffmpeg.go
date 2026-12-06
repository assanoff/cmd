// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package ffmpeg is what media asks of ffmpeg and ffprobe: reading the
// chapters, title and cover an audio file carries and writing new ones into
// it, finding the silence a file opens with and cutting it off, taking the
// sound out of a video, squaring a picture into a cover, and joining tracks
// into one file.
//
// Writing chapters and cutting stream-copy the audio, so the sound stays
// bit-identical; only ToMP3, Square and a Join of tracks that differ in
// format encode anything. Every function that
// writes takes the path to write as given: putting the result in place, whole
// or not at all, is the caller's business.
package ffmpeg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Chapter is a chapter inside an audio file.
type Chapter struct {
	Start, End time.Duration
	Title      string
}

// Info is what an audio file says about itself.
type Info struct {
	Duration time.Duration
	Title    string
	Chapters []Chapter
	HasCover bool
}

// Probe reads a file's length, title, chapters and whether it holds a cover.
func Probe(path string) (Info, error) {
	out, err := run("ffprobe", "-v", "error", "-print_format", "json",
		"-show_format", "-show_chapters", "-show_streams", path)
	if err != nil {
		return Info{}, err
	}
	var doc struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Chapters []struct {
			Start string            `json:"start_time"`
			End   string            `json:"end_time"`
			Tags  map[string]string `json:"tags"`
		} `json:"chapters"`
		Streams []struct {
			Disposition map[string]int `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	info := Info{
		Duration: seconds(doc.Format.Duration),
		Title:    tag(doc.Format.Tags, "title"),
	}
	for _, c := range doc.Chapters {
		info.Chapters = append(info.Chapters, Chapter{
			Start: seconds(c.Start), End: seconds(c.End), Title: tag(c.Tags, "title"),
		})
	}
	for _, s := range doc.Streams {
		if s.Disposition["attached_pic"] == 1 {
			info.HasCover = true
		}
	}
	if info.Duration <= 0 {
		return info, fmt.Errorf("cannot read the duration of %s", filepath.Base(path))
	}
	return info, nil
}

// Cover returns the bytes of the cover a file carries, nil when it has none.
// They are the bytes that went in: covers are stream-copied both ways.
func Cover(path string) []byte {
	out, err := run("ffmpeg", "-hide_banner", "-loglevel", "error", "-i", path,
		"-map", "0:v:0", "-c", "copy", "-frames:v", "1", "-f", "image2pipe", "-")
	if err != nil {
		return nil
	}
	return out
}

// Options says what to write into a file besides its chapters.
type Options struct {
	Cover string // an image to attach as the cover; empty keeps the old one
	Title string // a new title; empty keeps the old one
}

// Write puts chapters into the audio file at path, in place. It goes through
// a temporary beside the file, because ffmpeg cannot read and write one path
// and a half-written episode is worse than an unchanged one.
//
// Everything the file already carries survives — its tags, its cover — and
// so does its modification time: a feed dates an episode by it, and new
// chapters do not make an episode new.
func Write(path string, chs []Chapter, o Options) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	probe, err := Probe(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".media-*"+filepath.Ext(path))
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_ = tmp.Close() // created to reserve the name; ffmpeg writes it
	defer func() { _ = os.Remove(tmpName) }()

	if err := embed(path, tmpName, chs, probe.Duration, o); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, info.Mode().Perm())
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chtimes(path, time.Time{}, info.ModTime())
}

func embed(src, dest string, chs []Chapter, total time.Duration,
	o Options,
) error {
	meta, err := tempFile("media-chapters-*.txt", Metadata(chs, total))
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(meta) }()

	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", src, "-i", meta,
	}
	if o.Cover != "" {
		args = append(args, "-i", o.Cover)
	}
	// Tags from the audio, only the chapters from the metadata file.
	args = append(args, "-map", "0:a", "-map_metadata", "0",
		"-map_chapters", "1", "-c:a", "copy")
	if o.Cover != "" {
		args = append(args, coverArgs(2)...)
	} else {
		args = append(args, "-map", "0:v?", "-c:v", "copy")
	}
	if o.Title != "" {
		args = append(args, "-metadata", "title="+o.Title)
	}
	_, err = run("ffmpeg", append(args, tail(dest)...)...)
	return err
}

// coverArgs attach the picture of the input numbered input as the cover:
// attached_pic makes players take it for cover art rather than for a
// one-frame video stream.
func coverArgs(input int) []string {
	return []string{
		"-map", strconv.Itoa(input) + ":v", "-c:v", "copy",
		"-disposition:v", "attached_pic",
		"-metadata:s:v", "title=Album cover",
		"-metadata:s:v", "comment=Cover (front)",
	}
}

// tempFile writes data into a new temporary file and returns its name.
func tempFile(pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Metadata renders chapters in ffmpeg's metadata format. Each chapter ends a
// millisecond before the next begins and the last at the end of the file:
// an overlap makes some players show the wrong chapter at a boundary.
func Metadata(chs []Chapter, total time.Duration) []byte {
	var b bytes.Buffer
	b.WriteString(";FFMETADATA1\n")
	for i, c := range chs {
		start := c.Start.Milliseconds()
		end := total.Milliseconds()
		if i+1 < len(chs) {
			end = chs[i+1].Start.Milliseconds() - 1
		}
		end = max(end, start)
		fmt.Fprintf(&b, "\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n",
			start, end, escape(c.Title))
	}
	return b.Bytes()
}

// escape quotes what ffmetadata reads as syntax.
func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `=`, `\=`, `;`, `\;`, `#`, `\#`,
		"\n", " ").Replace(s)
}

func seconds(s string) time.Duration {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return time.Duration(f * float64(time.Second))
}

// tag reads a tag whatever the case of its key: ID3 frames come back as
// "title" from one file and "TITLE" from another.
func tag(tags map[string]string, key string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

// ErrMissing is returned when ffmpeg or ffprobe is not installed.
var ErrMissing = errors.New("ffmpeg is not installed (it is needed for this)")

func run(name string, args ...string) ([]byte, error) {
	if _, err := exec.LookPath(name); err != nil {
		return nil, ErrMissing
	}
	cmd := exec.Command(name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s: %s", name, msg)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}
