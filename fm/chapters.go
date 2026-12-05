// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/ffmpeg"
	"github.com/assanoff/cmd/fm/internal/pl"
)

type chaptersOpts struct {
	title, cover, list, plOut string
	sw                        switches
}

func chaptersCommand() *command {
	fs := flag.NewFlagSet("chapters", flag.ContinueOnError)
	var o chaptersOpts
	fs.StringVar(&o.title, "t", "", "set the file's title too")
	fs.StringVar(&o.cover, "i", "", "attach this image as the cover")
	fs.StringVar(&o.list, "l", "", "read the tracklist from this file")
	fs.StringVar(&o.plOut, "p", "", "also write the tracklist as a .pl descriptor here")
	o.sw.register(fs, "write the chapters even if the file already has them")
	return &command{
		name:  "chapters",
		usage: "chapters [-t title] [-i cover] [-l list] [-p out.pl] [-f] [-n] [-q] <audio|dir> [tracklist]",
		short: "Write a timecoded tracklist into an audio file as chapters",
		flags: fs,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 || len(args) > 2 {
				return usagef("chapters takes an audio file or a directory, and a tracklist")
			}
			if len(args) == 2 {
				if o.list != "" {
					return usagef("name the tracklist with -l or as an argument, not both")
				}
				o.list = args[1]
			}
			info, err := os.Stat(args[0])
			if err != nil {
				return err
			}
			if info.IsDir() {
				if o.list != "" || o.plOut != "" || o.title != "" || o.cover != "" {
					return usagef("-l, -p, -t and -i name one file; in a directory " +
						"each file's .pl is found beside it")
				}
				return chaptersDir(args[0], &o)
			}
			return chaptersFile(args[0], &o)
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
		if _, err := os.Stat(stem(path) + ".pl"); err != nil {
			continue
		}
		found = true
		one := *o
		one.list = stem(path) + ".pl"
		if err := chaptersFile(path, &one); err != nil {
			o.sw.say("%s: %v", e.Name(), err)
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

func chaptersFile(audio string, o *chaptersOpts) error {
	text, source, err := tracklist(audio, o.list)
	if err != nil {
		return err
	}
	var list []pl.Chapter
	if strings.EqualFold(filepath.Ext(source), ".pl") {
		list = pl.ParsePL(text).Chapters
	} else {
		list = pl.Parse(text)
	}
	list, dropped := pl.Order(list)
	for _, c := range dropped {
		o.sw.say("%s: skipping %q at %s, it does not move forward",
			filepath.Base(audio), c.Title, pl.Stamp(c.Start))
	}
	if len(list) == 0 {
		return fmt.Errorf("no tracklist lines in %s", source)
	}
	chs := make([]ffmpeg.Chapter, len(list))
	for i, c := range list {
		chs[i] = ffmpeg.Chapter{Start: c.Start, Title: c.Title}
	}

	if o.plOut != "" {
		title := cmpOr(o.title, filepath.Base(stem(audio)))
		doc := pl.Format(pl.Doc{Title: title, Chapters: list})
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
			feed.Count(len(chs), "chapter"), source)
		for _, c := range chs {
			fmt.Fprintf(os.Stderr, "%10s  %s\n", pl.Stamp(c.Start), c.Title)
		}
		return nil
	}
	o.sw.say("%s: writing %s from %s", filepath.Base(audio),
		feed.Count(len(chs), "chapter"), source)
	if err := ffmpeg.Write(audio, chs, ffmpeg.Options{Cover: o.cover, Title: o.title}); err != nil {
		return err
	}
	fmt.Println(audio)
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

// tracklist finds the text to read chapters from: a named file, then
// standard input, then the .pl beside the audio.
//
// The pipe outranks the sibling on purpose: piping a description in is a
// choice, while a .pl beside the file is often left from an earlier run.
func tracklist(audio, list string) (text, source string, err error) {
	if list != "" {
		b, err := os.ReadFile(list)
		if err != nil {
			return "", "", err
		}
		return string(b), list, nil
	}
	if b, ok := readStdin(); ok {
		return string(b), "standard input", nil
	}
	sidecar := stem(audio) + ".pl"
	if b, err := os.ReadFile(sidecar); err == nil {
		return string(b), sidecar, nil
	}
	return "", "", usagef("no tracklist: name one, pipe one in or put a .pl beside the audio")
}

// readStdin returns what was piped in. Only a pipe or a redirected file
// counts — standard input may be a socket inherited from whatever started
// the process, and reading that would hang — and an empty pipe does not, so
// the .pl beside the audio is still found under cron.
func readStdin() ([]byte, bool) {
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
	fmt.Println(path)
	return nil
}

func stem(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path))
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
