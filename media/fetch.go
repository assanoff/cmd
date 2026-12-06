// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/assanoff/cmd/media/internal/ytdlp"
)

type fetchOpts struct {
	dir, lang string
	video     bool
	sw        switches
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
	o.sw.register(f, "download again what was downloaded before")
	return &command{
		name:  "fetch",
		usage: "[--video] [-l code] [-d dir] [-f] [-n] [-q] <url>... [-- yt-dlp args]",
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
	n := 0
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if path := strings.TrimSpace(sc.Text()); path != "" {
			_, _ = fmt.Fprintln(stdout, filepath.Clean(path))
			n++
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("yt-dlp failed (%v); what it fetched is listed above", err)
	}
	if n == 0 {
		o.sw.say("nothing new to fetch: %s lists it all (-f fetches again)", req.Archive())
	}
	return nil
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
