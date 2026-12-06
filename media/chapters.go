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
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
	"github.com/assanoff/cmd/media/internal/pl"
)

type chaptersOpts struct {
	title, cover, plOut string
	sw                  switches
}

func chaptersCommand() *command {
	f := newFlags("chapters")
	var o chaptersOpts
	f.stringVar(&o.title, "", "title", "text", "", "set the file's title too")
	f.stringVar(&o.cover, "", "cover", "image", "", "attach this image as the cover")
	f.stringVar(&o.plOut, "", "pl", "file", "",
		"also write the tracklist as a .pl descriptor here")
	o.sw.register(f, "write the chapters even if the file already has them")
	return &command{
		name: "chapters",
		usage: "[--title text] [--cover image] [--pl out.pl] [-f] [-n] [-q] " +
			"<audio|dir> [tracklist|-]",
		short: "Write a timecoded tracklist into an audio file as chapters",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 || len(args) > 2 {
				return usagef("chapters takes an audio file or a directory, and a tracklist")
			}
			info, err := os.Stat(args[0])
			if err != nil {
				return err
			}
			if info.IsDir() {
				if len(args) == 2 || o.plOut != "" || o.title != "" || o.cover != "" {
					return usagef("a tracklist, --pl, --title and --cover name one " +
						"file; in a directory each file's .pl is found beside it")
				}
				return chaptersDir(args[0], &o)
			}
			var list string
			if len(args) == 2 {
				list = args[1]
			}
			return chaptersFile(args[0], list, &o)
		},
	}
}

// chaptersDir does every audio file of a directory that has a .pl beside it.
func chaptersDir(dir string, o *chaptersOpts) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failed, found bool
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".mp3") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		sidecar := stem(path) + ".pl"
		if _, err := os.Stat(sidecar); err != nil {
			continue
		}
		found = true
		if err := chaptersFile(path, sidecar, o); err != nil {
			o.sw.warn("%s: %v", e.Name(), err)
			failed = true
		}
	}
	if !found {
		return fmt.Errorf("no audio file in %s has a .pl beside it", dir)
	}
	if failed {
		return errors.New("some files were not written")
	}
	return nil
}

func chaptersFile(audio, list string, o *chaptersOpts) error {
	text, source, err := tracklist(audio, list)
	if err != nil {
		return err
	}
	var chapters []pl.Chapter
	if strings.EqualFold(filepath.Ext(source), ".pl") {
		chapters = pl.ParsePL(text).Chapters
	} else {
		chapters = pl.Parse(text)
	}
	chapters, dropped := pl.Order(chapters)
	for _, c := range dropped {
		o.sw.say("%s: skipping %q at %s, it does not move forward",
			filepath.Base(audio), c.Title, pl.Stamp(c.Start))
	}
	if len(chapters) == 0 {
		return fmt.Errorf("no tracklist lines in %s", source)
	}
	chs := make([]ffmpeg.Chapter, len(chapters))
	for i, c := range chapters {
		chs[i] = ffmpeg.Chapter{Start: c.Start, Title: c.Title}
	}

	if o.plOut != "" {
		title := cmp.Or(o.title, filepath.Base(stem(audio)))
		doc := pl.Format(pl.Doc{Title: title, Chapters: chapters})
		if err := writeIfChanged(o.plOut, doc, &o.sw); err != nil {
			return err
		}
	}

	info, err := ffmpeg.Probe(audio)
	if err != nil {
		return err
	}
	if !o.sw.force && upToDate(audio, info, chs, o) {
		o.sw.say("%s: chapters up to date", filepath.Base(audio))
		return nil
	}
	if o.sw.dry {
		o.sw.say("%s: would write %s from %s", filepath.Base(audio),
			count(len(chs), "chapter"), source)
		for _, c := range chs {
			_, _ = fmt.Fprintf(stderr, "%10s  %s\n", pl.Stamp(c.Start), c.Title)
		}
		return nil
	}
	o.sw.say("%s: writing %s from %s", filepath.Base(audio),
		count(len(chs), "chapter"), source)
	err = ffmpeg.Write(audio, chs, ffmpeg.Options{Cover: o.cover, Title: o.title})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, audio)
	return nil
}

// upToDate reports whether the file already carries exactly these chapters,
// and the title and cover asked for: writing them again would change
// nothing but the file's bytes.
func upToDate(audio string, info ffmpeg.Info, chs []ffmpeg.Chapter,
	o *chaptersOpts,
) bool {
	if len(info.Chapters) != len(chs) {
		return false
	}
	for i, c := range chs {
		have := info.Chapters[i]
		if have.Title != c.Title || (have.Start-c.Start).Abs() > 5*time.Millisecond {
			return false
		}
	}
	if o.title != "" && info.Title != o.title {
		return false
	}
	if o.cover != "" {
		want, err := os.ReadFile(o.cover)
		if err != nil || !bytes.Equal(ffmpeg.Cover(audio), want) {
			return false
		}
	}
	return true
}

// tracklist finds the text to read chapters from: a named file, or standard
// input when it is named "-"; then, with none named, standard input when
// something is piped in, then the .pl beside the audio.
//
// The pipe outranks the sibling on purpose: piping a description in is a
// choice, while a .pl beside the file is often left from an earlier run.
func tracklist(audio, list string) (text, source string, err error) {
	switch list {
	case "-":
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", "", err
		}
		return string(b), "standard input", nil
	case "":
	default:
		b, err := os.ReadFile(list)
		if err != nil {
			return "", "", err
		}
		return string(b), list, nil
	}
	if b, ok := piped(); ok {
		return string(b), "standard input", nil
	}
	sidecar := stem(audio) + ".pl"
	if b, err := os.ReadFile(sidecar); err == nil {
		return string(b), sidecar, nil
	}
	return "", "", usagef("no tracklist: name one, pipe one in or put a .pl beside the audio")
}

// piped returns what was piped in. Only a pipe or a redirected file counts —
// standard input may be a socket inherited from whatever started the
// process, and reading that would hang — and an empty pipe does not, so the
// .pl beside the audio is still found under cron.
func piped() ([]byte, bool) {
	info, err := os.Stdin.Stat()
	if err != nil {
		return nil, false
	}
	if mode := info.Mode(); mode&os.ModeNamedPipe == 0 && !mode.IsRegular() {
		return nil, false
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, false
	}
	return b, true
}

// writeIfChanged writes data to path unless the file already holds it.
func writeIfChanged(path string, data []byte, sw *switches) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) && !sw.force {
		sw.say("%s: up to date", path)
		return nil
	}
	if sw.dry {
		sw.say("%s: would be written", path)
		return nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, path)
	return nil
}

func stem(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path))
}
