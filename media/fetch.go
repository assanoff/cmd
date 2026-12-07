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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// yt-dlp's errors and its progress, read off its output below, go to
	// standard error from two goroutines.
	errs := &lockedWriter{w: stderr}
	cmd.Stderr = errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// yt-dlp writes its progress to standard output too, quiet as --print
	// makes it, each update after a carriage return; the paths come each on
	// a line of its own. The progress goes on to standard error, where it is
	// redrawn in place as it was meant to be.
	var paths []string
	bar := false
	sc := bufio.NewScanner(out)
	sc.Split(scanCRLines)
	for sc.Scan() {
		text := sc.Text()
		switch path := strings.TrimSpace(text); {
		case path == "":
		case strings.HasPrefix(path, "[download]"):
			_, _ = fmt.Fprint(errs, "\r"+text)
			bar = true
		default:
			if bar {
				_, _ = fmt.Fprintln(errs)
				bar = false
			}
			paths = append(paths, filepath.Clean(path))
			_, _ = fmt.Fprintln(stdout, paths[len(paths)-1])
		}
	}
	if bar {
		_, _ = fmt.Fprintln(errs)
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

// lockedWriter lets goroutines write to w in turn. It has no ReadFrom of its
// own: exec copies into a *bytes.Buffer with that of bytes.Buffer, which
// would drop what another goroutine wrote meanwhile.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// scanCRLines is bufio.ScanLines that ends a line at a carriage return as
// well, and drops neither.
func scanCRLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// sidecars makes what yt-dlp left beside each download into what fm reads:
// its metadata into NAME.pl, its picture into a square NAME.jpg. A
// playlist's own go into .playlist.pl and .playlist.jpg in the directory.
func (o *fetchOpts) sidecars(paths []string, dir string) error {
	list := filepath.Join(dir, ytdlp.Playlist)
	stems := []string{list}
	pictures := [][2]string{{filepath.Join(dir, ytdlp.PlaylistPicture) + ".jpg", list + ".jpg"}}
	for _, p := range paths {
		stems = append(stems, stem(p))
		pictures = append(pictures, [2]string{stem(p) + ".jpg", stem(p) + ".jpg"})
	}
	var errs []error
	for _, s := range stems {
		if o.pl {
			errs = append(errs, writePL(s))
		}
	}
	for _, p := range pictures {
		if o.cover {
			errs = append(errs, squareThumbnail(p[0], p[1]))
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
	if old, err := os.ReadFile(stem + ".pl"); err != nil || !bytes.Equal(old, doc) {
		if err := os.WriteFile(stem+".pl", doc, 0o644); err != nil {
			return err
		}
	}
	return os.Remove(src)
}

// errUnchanged stops place from putting in a result that is what is there.
var errUnchanged = errors.New("unchanged")

// squareThumbnail makes the picture at src a square cover at dest, and
// removes src if it is another file. A cover that comes out as it is already
// is not written: yt-dlp fetches a playlist's picture on every run, and a
// cover with a new date would make a mix of the directory out of date.
func squareThumbnail(src, dest string) error {
	if !exists(src) {
		return nil
	}
	err := place(dest, func(tmp string) error {
		if err := ffmpeg.Square(src, tmp, coverSize, ""); err != nil {
			return err
		}
		if a, b := readOr(tmp), readOr(dest); a != nil && bytes.Equal(a, b) {
			return errUnchanged
		}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		err = nil
	}
	if err == nil && src != dest {
		err = os.Remove(src)
	}
	return err
}

// readOr returns what is in a file, or nil.
func readOr(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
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
