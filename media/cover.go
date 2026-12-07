// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
	"github.com/assanoff/cmd/media/internal/ytdlp"
)

// coverSize is the side of a cover, what Apple asks of podcast art.
const coverSize = 1400

// pictureExts are the sources taken as a picture rather than a video.
var pictureExts = []string{".jpg", ".jpeg", ".png", ".webp", ".bmp", ".gif", ".tif", ".tiff"}

type coverOpts struct {
	output string
	size   int
	at     string
	sw     switches
}

func coverCommand() *command {
	f := newFlags("cover")
	var o coverOpts
	f.stringVar(&o.output, "o", "output", "file", "",
		"write the cover here (default: beside the source, as .jpg)")
	f.intVar(&o.size, "", "size", "pixels", coverSize, "the side of the square")
	f.stringVar(&o.at, "", "at", "time", "0:05", "the moment of a video to take")
	o.sw.register(f, "write the cover although it is there")
	return &command{
		name:  "cover",
		usage: "[-o file] [--size pixels] [--at time] [-f] [-n] [-q] <picture|video|url>",
		short: "Make square cover art from a picture, a video frame or a video's page",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) != 1 {
				return usagef("cover takes one picture, video or URL")
			}
			if o.size < 16 {
				return usagef("--size is the side of the square in pixels, 16 at least")
			}
			return o.cover(args[0])
		},
	}
}

func (o *coverOpts) cover(src string) error {
	url := strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://")
	dest := o.output
	if dest == "" {
		dest = o.destFor(src, url)
	}
	if !o.sw.force && exists(dest) {
		o.sw.say("%s is there already", dest)
		return nil
	}
	if o.sw.dry {
		o.sw.say("would write a %d×%d cover from %s into %s", o.size, o.size, src, dest)
		return nil
	}

	at := ""
	switch {
	case url:
		dir, err := os.MkdirTemp("", "media-cover-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		o.sw.say("fetching the thumbnail of %s", src)
		if src, err = ytdlp.Thumbnail(src, dir); err != nil {
			return err
		}
	case !isPicture(src):
		at = o.at
	}
	err := place(dest, func(tmp string) error { return ffmpeg.Square(src, tmp, o.size, at) })
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, dest)
	return nil
}

// destFor names the cover of src when -o does not: cover.jpg for a page,
// whose own name is not known, and the source's name with .jpg otherwise. A
// cover never takes the place of its source: photo.jpg gets photo-1400.jpg.
func (o *coverOpts) destFor(src string, url bool) string {
	if url {
		return "cover.jpg"
	}
	stem := strings.TrimSuffix(src, filepath.Ext(src))
	if dest := stem + ".jpg"; !samePath(src, dest) {
		return dest
	}
	return fmt.Sprintf("%s-%d.jpg", stem, o.size)
}

func isPicture(path string) bool {
	return slices.Contains(pictureExts, strings.ToLower(filepath.Ext(path)))
}
