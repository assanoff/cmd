// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
	"github.com/assanoff/cmd/media/internal/pl"
)

type mixOpts struct {
	output, title, description, artist, cover string
	sw                                        switches
}

func mixCommand() *command {
	f := newFlags("mix")
	var o mixOpts
	f.stringVar(&o.output, "o", "output", "file", "",
		"write the mix here (default: named after --title or the directory, "+
			"in the current directory)")
	f.stringVar(&o.title, "", "title", "text", "", "the mix's title (default: its file's name)")
	f.stringVar(&o.description, "", "description", "text", "",
		"the description in the .pl (default: how many tracks)")
	f.stringVar(&o.artist, "", "artist", "name", "",
		"the artist of a track whose tags and name carry none")
	f.stringVar(&o.cover, "", "cover", "image", "", "attach this image as the cover")
	o.sw.register(f, "join again although the mix is up to date")
	return &command{
		name: "mix",
		usage: "[-o file] [--title text] [--description text] [--artist name] " +
			"[--cover image] [-f] [-n] [-q] <dir|audio>...",
		short: "Join audio files into one, with a timecoded tracklist and chapters",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 {
				return usagef("mix takes a directory of tracks, or the tracks in order")
			}
			return o.mix(args)
		},
	}
}

func (o *mixOpts) mix(operands []string) error {
	out := cmp.Or(o.output, defaultMixName(o.title, operands))
	paths, err := mixTracks(operands, out)
	if err != nil {
		return err
	}
	if o.cover != "" {
		if _, err := os.Stat(o.cover); err != nil {
			return err
		}
	}

	// Every track is measured before anything is written: -n shows the
	// real timecodes, and a file that cannot be read fails the run before
	// an hour of encoding rather than after.
	tracks := make([]ffmpeg.Track, len(paths))
	err = each(len(paths), func(i int) (err error) {
		tracks[i], err = ffmpeg.ProbeTrack(paths[i])
		return err
	})
	if err != nil {
		return err
	}
	copied := ffmpeg.Copyable(tracks, out)
	if copied {
		err = each(len(tracks), func(i int) (err error) {
			tracks[i].Coded, err = ffmpeg.CodedLength(tracks[i].Path)
			return err
		})
		if err != nil {
			return err
		}
	}

	title := cmp.Or(o.title, strings.TrimSuffix(filepath.Base(out), filepath.Ext(out)))
	chapters := make([]pl.Chapter, len(tracks))
	var at time.Duration
	for i, t := range tracks {
		chapters[i] = pl.Chapter{Start: at, Title: label(t, o.artist)}
		at += t.Length(copied)
	}
	doc := pl.Format(pl.Doc{
		Title:       title,
		Description: cmp.Or(o.description, count(len(tracks), "track")),
		Chapters:    chapters,
	})
	sidecar := stem(out) + ".pl"
	if !o.sw.force && o.upToDate(out, sidecar, doc, paths) {
		o.sw.say("%s: up to date", out)
		return nil
	}

	how := "by stream copy"
	if !copied {
		how = "encoding them again, as they differ in format"
	}
	if o.sw.dry {
		o.sw.say("would join %s into %s, %s long, %s, and write %s",
			count(len(tracks), "track"), out, pl.Stamp(at), how, sidecar)
		if !o.sw.quiet {
			for _, c := range chapters {
				_, _ = fmt.Fprintf(stderr, "%10s  %s\n", pl.Stamp(c.Start), c.Title)
			}
		}
		return nil
	}

	o.sw.say("joining %s into %s, %s", count(len(tracks), "track"), out, how)
	chs := make([]ffmpeg.Chapter, len(chapters))
	for i, c := range chapters {
		chs[i] = ffmpeg.Chapter{Start: c.Start, Title: c.Title}
	}
	err = place(out, func(tmp string) error {
		return ffmpeg.Join(tmp, tracks, copied, chs, ffmpeg.Options{Cover: o.cover, Title: title})
	})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, out)
	// The .pl goes second: a mix that failed must not leave a .pl that
	// says it is up to date.
	return writeIfChanged(sidecar, doc, &o.sw)
}

// upToDate reports whether the mix is there with the .pl it would get now,
// and is newer than its tracks and its cover. The .pl holds the tracks'
// order, names and lengths and the title, so a change to any of those
// shows in it; a track or a cover changed in place shows in the dates.
func (o *mixOpts) upToDate(out, sidecar string, doc []byte, paths []string) bool {
	if old, err := os.ReadFile(sidecar); err != nil || !bytes.Equal(old, doc) {
		return false
	}
	info, err := os.Stat(out)
	if err != nil {
		return false
	}
	if o.cover != "" {
		paths = append(slices.Clip(paths), o.cover)
	}
	for _, p := range paths {
		if in, err := os.Stat(p); err != nil || in.ModTime().After(info.ModTime()) {
			return false
		}
	}
	return true
}

// mixTracks turns operands into the tracks of a mix, in order. A directory
// gives the audio files directly in it, in the order a file manager shows
// them; files named outright keep the order they are named in, which is how
// a set is given an order of its own. The mix itself is left out of a
// directory, where the second run finds the first one's; named outright, it
// is a mistake that would write the mix over one of its tracks.
func mixTracks(operands []string, out string) ([]string, error) {
	var paths []string
	for _, op := range operands {
		if samePath(op, out) {
			return nil, usagef("%s is a track and the mix: -o names another file", op)
		}
		ins, err := collect([]string{op}, audioExts, false)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(ins, func(a, b input) int {
			return natural(filepath.Base(a.path), filepath.Base(b.path))
		})
		for _, in := range ins {
			if !samePath(in.path, out) {
				paths = append(paths, in.path)
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no audio files in %s", strings.Join(operands, ", "))
	}
	return paths, nil
}

// defaultMixName names a mix in the current directory: after its title,
// after the one directory it is made of, or Mix.
func defaultMixName(title string, operands []string) string {
	name := title
	if name == "" && len(operands) == 1 {
		if info, err := os.Stat(operands[0]); err == nil && info.IsDir() {
			if abs, err := filepath.Abs(operands[0]); err == nil {
				name = filepath.Base(abs)
			}
		}
	}
	return cmp.Or(fileName(name), "Mix") + ".mp3"
}

// fileName makes a title into a name every system takes: what Windows
// refuses in a name becomes a space, and trailing dots go.
func fileName(title string) string {
	s := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
	return strings.TrimRight(strings.Join(strings.Fields(s), " "), ". ")
}

// position is the "007. " a downloader puts in front of a name to keep a
// playlist's order: a place in the list, not part of the title.
var position = regexp.MustCompile(`^[0-9]+[.)] +`)

// fullwidth undoes what yt-dlp does to a title on Windows to make it a file
// name: the characters Windows refuses are written as their fullwidth
// lookalikes, and would end up in the chapters.
var fullwidth = strings.NewReplacer(
	"｜", "|", "＂", `"`, "：", ":", "？", "?", "＊", "*",
	"＜", "<", "＞", ">", "⧸", "/", "⧹", `\`)

// label names a track's chapter "Artist — Track". The tags come first,
// being what the uploader meant; then the file's name, which for a rip is
// usually "Artist - Track.mp3"; then fallback for the artist. A title tag
// shaped "Artist - Track" is split before the name is.
func label(t ffmpeg.Track, fallback string) string {
	base := filepath.Base(t.Path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = fullwidth.Replace(position.ReplaceAllString(base, ""))
	artist, track := t.Artist, cmp.Or(t.Title, base)
	if artist == "" {
		if a, b, ok := strings.Cut(track, " - "); ok {
			artist, track = a, b
		} else if a, b, ok := strings.Cut(base, " - "); ok {
			artist, track = a, b
		}
	}
	if artist = cmp.Or(artist, fallback); artist == "" {
		return track
	}
	return artist + " — " + track
}

// natural orders names the way people number them and file managers show
// them: "2 x" before "10 x", and "b" after "A".
func natural(a, b string) int {
	x, y := a, b
	for x != "" && y != "" {
		dx, dy := digits(x), digits(y)
		if dx > 0 && dy > 0 {
			nx, ny := strings.TrimLeft(x[:dx], "0"), strings.TrimLeft(y[:dy], "0")
			if c := cmp.Or(cmp.Compare(len(nx), len(ny)), strings.Compare(nx, ny)); c != 0 {
				return c
			}
			x, y = x[dx:], y[dy:]
			continue
		}
		rx, sx := utf8.DecodeRuneInString(x)
		ry, sy := utf8.DecodeRuneInString(y)
		if c := cmp.Compare(unicode.ToLower(rx), unicode.ToLower(ry)); c != 0 {
			return c
		}
		x, y = x[sx:], y[sy:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(a, b))
}

// digits counts the digits s opens with.
func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// each runs do for 0 to n-1, defaultJobs at a time, and reports every
// failure: a mix with two unreadable tracks says so once, not twice.
func each(n int, do func(i int) error) error {
	errs := make([]error, n)
	slots := make(chan struct{}, defaultJobs())
	var wg sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			errs[i] = do(i)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}
