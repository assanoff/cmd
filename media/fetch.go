// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
	"github.com/assanoff/cmd/media/internal/pl"
	"github.com/assanoff/cmd/media/internal/ytdlp"
)

type fetchOpts struct {
	dir, lang        string
	video, pl, cover bool
	sw               switches
}

func fetchCommand() *command {
	f := newFlags("fetch")
	f.passthrough = true
	var o fetchOpts
	f.stringVar(&o.dir, "d", "output-dir", "dir", "",
		"download into dir (default: the current directory)")
	f.boolVar(&o.video, "", "video", "download the video, as MP4 up to 1080p, not its sound")
	f.stringVar(&o.lang, "l", "lang", "code", "",
		"the language of the audio track to take, where there are several")
	f.boolVar(&o.pl, "", "pl", "write beside each a .pl of its title, description and chapters")
	f.boolVar(&o.cover, "", "cover", "write beside each a square cover, from its picture")
	o.sw.register(f, "download again what was downloaded before")
	return &command{
		name: "fetch",
		usage: "[--video] [-l code] [-d dir] [--pl] [--cover] [-f] [-n] [-q] " +
			"<url>... [-- yt-dlp args]",
		short: "Download the sound of videos and playlists as MP3, or the videos",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 {
				return usagef("fetch takes the URLs of videos or playlists")
			}
			req := ytdlp.Fetch{
				URLs:  args,
				Dir:   cmp.Or(o.dir, "."),
				Video: o.video,
				Lang:  o.lang,
				Again: o.sw.force,
				Extra: f.rest,
				Info:  o.pl,

				Thumbnail: o.cover,
			}
			if o.sw.dry {
				return o.list(req)
			}
			return o.fetch(req)
		},
	}
}

// fetch downloads, with yt-dlp's progress on standard error, and prints the
// path of each file once it is in place.
func (o *fetchOpts) fetch(req ytdlp.Fetch) error {
	if err := os.MkdirAll(req.Dir, 0o755); err != nil {
		return err
	}
	// --print makes yt-dlp quiet but for errors; its progress is asked back,
	// unless -q wants nothing but the errors.
	extra := "--progress"
	if o.sw.quiet {
		extra = "--no-warnings"
	}
	cmd, err := ytdlp.Command(append([]string{extra}, req.Args()...)...)
	if err != nil {
		return err
	}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var paths []string
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if path := strings.TrimSpace(sc.Text()); path != "" {
			paths = append(paths, filepath.Clean(path))
			_, _ = fmt.Fprintln(stdout, paths[len(paths)-1])
		}
	}
	failed := cmd.Wait()
	// What was fetched gets its .pl and cover even when something else
	// failed.
	if err := o.sidecars(paths, req.Dir); err != nil {
		return err
	}
	if failed != nil {
		return fmt.Errorf("yt-dlp failed (%v); what it fetched is listed above", failed)
	}
	if len(paths) == 0 {
		o.sw.say("nothing new to fetch: %s lists it all (-f fetches again)", req.Archive())
	}
	return nil
}

// sidecars makes what yt-dlp left beside each download into what fm reads:
// its metadata into NAME.pl, its picture into a square NAME.jpg. A
// playlist's own go into .playlist.pl and .playlist.jpg in the directory.
func (o *fetchOpts) sidecars(paths []string, dir string) error {
	stems := []string{filepath.Join(dir, ytdlp.Playlist)}
	for _, p := range paths {
		stems = append(stems, stem(p))
	}
	var errs []error
	for _, s := range stems {
		if o.pl {
			errs = append(errs, writePL(s))
		}
		if o.cover {
			errs = append(errs, squareThumbnail(s))
		}
	}
	return errors.Join(errs...)
}

// writePL makes stem.info.json into stem.pl: the title, the description
// with its tracklist taken out and the page's address added, and the
// chapters, which are the site's own where it has them and are read off the
// description otherwise.
func writePL(stem string) error {
	src := stem + ".info.json"
	in, err := ytdlp.ReadInfo(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var chapters []pl.Chapter
	for _, c := range in.Chapters {
		start := time.Duration(c.Start * float64(time.Second))
		chapters = append(chapters, pl.Chapter{Start: start, Title: c.Title})
	}
	if len(chapters) == 0 {
		chapters = pl.Parse(in.Description)
	}
	chapters, _ = pl.Order(chapters)
	desc := pl.Prose(in.Description)
	if in.URL != "" && !strings.Contains(desc, in.URL) {
		desc = strings.TrimSpace(desc + "\n\n" + in.URL)
	}
	doc := pl.Format(pl.Doc{Title: in.Title, Description: desc, Chapters: chapters})
	if err := os.WriteFile(stem+".pl", doc, 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}

// squareThumbnail makes the picture at stem.jpg a square cover in place.
// yt-dlp writes a playlist's picture afresh on every run, so a cover is
// never squared twice.
func squareThumbnail(stem string) error {
	src := stem + ".jpg"
	if !exists(src) {
		return nil
	}
	return place(src, func(tmp string) error {
		return ffmpeg.Square(src, tmp, coverSize, "")
	})
}

// list says what fetch would download, asking the site but writing nothing.
func (o *fetchOpts) list(req ytdlp.Fetch) error {
	args := req.ListArgs()
	if o.sw.quiet {
		args = append([]string{"--no-warnings"}, args...)
	}
	cmd, err := ytdlp.Command(args...)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("yt-dlp failed (%v)", err)
	}
	ext := ".mp3"
	if req.Video {
		ext = ".mp4"
	}
	n := 0
	for line := range strings.Lines(out.String()) {
		if name := strings.TrimSpace(line); name != "" {
			o.sw.say("would fetch %s", filepath.Join(req.Dir, name+ext))
			n++
		}
	}
	if n == 0 {
		o.sw.say("nothing new to fetch: %s lists it all", req.Archive())
	}
	return nil
}
