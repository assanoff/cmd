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
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/assanoff/cmd/fm/internal/library"
	"github.com/assanoff/cmd/fm/internal/pl"
)

type addOpts struct {
	show, title string
	mix, hear   bool
	sw          switches
}

func addCommand() *command {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	var o addOpts
	fs.StringVar(&o.show, "d", ".", "the show to add to, made if it is not there")
	fs.StringVar(&o.title, "title", "",
		"the episode's title, and its file's name; for one operand")
	fs.BoolVar(&o.mix, "mix", false,
		"join a playlist into one episode with a chapter per video")
	fs.BoolVar(&o.hear, "hear", false,
		"transcribe the new episodes with ai hear, in the show's LANGUAGE")
	o.sw.register(fs, "download and make again what is there already")
	return &command{
		name:  "add",
		usage: "add [-d show] [-title text] [-mix] [-hear] [-f] [-n] [-q] <url|file>...",
		short: "Add videos, playlists and files to a show as episodes",
		flags: fs,
		run: func(ctx context.Context, args []string) error {
			return o.add(ctx, args)
		},
	}
}

// add makes an episode of each operand, prints the paths of the new ones and
// says how to transcribe them, or does with -hear.
func (o *addOpts) add(ctx context.Context, ops []string) error {
	if err := o.check(ops); err != nil {
		return err
	}
	fresh, err := o.prepare()
	if err != nil {
		return err
	}
	var added []string
	var errs []error
	for _, op := range ops {
		paths, err := o.addOne(ctx, op)
		for _, p := range paths {
			fmt.Println(p)
		}
		added = append(added, paths...)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", op, err))
		}
	}
	if len(added) > 0 {
		errs = append(errs, o.after(ctx, added, fresh))
	}
	return errors.Join(errs...)
}

// check turns down what cannot be added before anything is fetched.
func (o *addOpts) check(ops []string) error {
	switch {
	case len(ops) == 0:
		return usagef("add takes the URLs of videos or playlists, or audio and video files")
	case o.title != "" && len(ops) > 1:
		return usagef("-title names one episode, and there are %d operands", len(ops))
	case o.title != "" && fileName(o.title) == "":
		return usagef("-title %q makes no file name", o.title)
	}
	for _, op := range ops {
		if isURL(op) {
			continue
		}
		if o.mix {
			return usagef("-mix joins a playlist, and %s is no URL", op)
		}
		info, err := os.Stat(op)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return usagef("%s is a directory: name its files, and the show with -d", op)
		}
	}
	return nil
}

// prepare makes sure the show can take episodes, and reports whether it is
// new: made now, or with no episode and no fm.conf yet. A shelf of shows
// cannot take them: an episode in it would make it one show and hide the
// others.
func (o *addOpts) prepare() (fresh bool, err error) {
	info, err := os.Stat(o.show)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if o.sw.dry {
			return true, nil
		}
		return true, os.MkdirAll(o.show, 0o755)
	case err != nil:
		return false, err
	case !info.IsDir():
		return false, fmt.Errorf("%s is not a directory", o.show)
	}
	lib, err := library.Open(o.show, library.Config{})
	if err != nil {
		return false, err
	}
	shows, err := lib.Shows()
	if err != nil {
		return false, err
	}
	for _, s := range shows {
		if s.Dir != lib.Root() {
			return false, usagef("%s is a shelf of shows: name one with -d, such as -d %s",
				o.show, filepath.Join(o.show, s.Name))
		}
	}
	return len(shows) == 0 && !exists(filepath.Join(o.show, library.ShowConfig)), nil
}

func (o *addOpts) addOne(ctx context.Context, op string) ([]string, error) {
	switch {
	case o.mix:
		return o.addMix(ctx, op)
	case isURL(op):
		return o.fetch(ctx, op)
	}
	// A file from the disk is named by -title from the start, so that a
	// second run finds its episode there.
	name := stem(filepath.Base(op))
	if o.title != "" {
		name = fileName(o.title)
	}
	dest := filepath.Join(o.show, name+".mp3")
	var paths []string
	var err error
	if strings.EqualFold(filepath.Ext(op), ".mp3") {
		paths, err = o.copyIn(op, dest)
	} else {
		paths, err = o.media(ctx, "audio", "-o", dest, op)
	}
	if err != nil || len(paths) == 0 {
		return paths, err
	}
	if err := o.bring(op, dest); err != nil {
		return paths, err
	}
	if o.title != "" {
		err = setTitle(stem(dest)+".pl", o.title)
	}
	return paths, err
}

// fetch makes an episode of a video, or one of each video of a playlist,
// named by its title, with its description and chapters in a .pl and its
// picture as its cover.
func (o *addOpts) fetch(ctx context.Context, u string) ([]string, error) {
	paths, err := o.media(ctx, "fetch", "--pl", "--cover", "-d", o.show, u)
	if o.title == "" || len(paths) == 0 {
		return paths, err
	}
	if len(paths) > 1 {
		return paths, errors.Join(err, usagef("-title names one episode, and %s gave %d; "+
			"-mix joins them into one", u, len(paths)))
	}
	path, rerr := o.retitle(paths[0])
	return []string{path}, errors.Join(err, rerr)
}

// retitle gives an episode the title of -title, in its .pl and in the names
// of its files.
func (o *addOpts) retitle(audio string) (string, error) {
	from := stem(audio)
	to := filepath.Join(filepath.Dir(audio), fileName(o.title))
	if err := setTitle(from+".pl", o.title); err != nil {
		return audio, err
	}
	if from == to {
		return audio, nil
	}
	if exists(to+".mp3") && !o.sw.force {
		return audio, fmt.Errorf("%s.mp3 is there already, and %s keeps its name (-f replaces it)",
			to, audio)
	}
	for _, ext := range []string{".pl", ".jpg"} {
		if err := os.Rename(from+ext, to+ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return audio, err
		}
	}
	return to + ".mp3", os.Rename(audio, to+".mp3")
}

// setTitle writes title over the first line of a .pl, which is the title.
func setTitle(path, title string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, rest, _ := strings.Cut(string(b), "\n")
	line := strings.Join(strings.Fields(title), " ")
	return os.WriteFile(path, []byte(line+"\n"+rest), 0o644)
}

// addMix makes one episode of a playlist: its videos' sound is kept in
// .tracks in the show, one directory for each playlist, and joined into an
// episode with a chapter for each, the playlist's title, description and
// cover. A second run downloads what the playlist gained and joins it all
// again, and leaves an episode that would not change alone.
func (o *addOpts) addMix(ctx context.Context, u string) ([]string, error) {
	tracks := filepath.Join(o.show, ".tracks", playlistID(u))
	_, ferr := o.media(ctx, "fetch", "--pl", "--cover", "-d", tracks, u)
	if !hasMP3(tracks) {
		if o.sw.dry {
			o.sw.say("would join the tracks of %s into one episode in %s", u, o.show)
		}
		return nil, ferr
	}
	about := readPL(filepath.Join(tracks, ".playlist.pl"))
	title := cmp.Or(o.title, about.Title, filepath.Base(tracks))
	out := filepath.Join(o.show, fileName(title)+".mp3")
	args := []string{"mix", "--title", title, "-o", out}
	if about.Description != "" {
		args = append(args, "--description", about.Description)
	}
	cover := filepath.Join(tracks, ".playlist.jpg")
	if exists(cover) {
		args = append(args, "--cover", cover)
	}
	written, err := o.media(ctx, append(args, tracks)...)
	// mix prints its .pl as well when it writes one.
	var paths []string
	for _, p := range written {
		if strings.EqualFold(filepath.Ext(p), ".mp3") {
			paths = append(paths, p)
		}
	}
	if err == nil && exists(cover) && !o.sw.dry && (len(paths) > 0 || !exists(stem(out)+".jpg")) {
		err = copyFile(cover, stem(out)+".jpg")
	}
	// A video the site no longer has fails the download but not the mix.
	return paths, errors.Join(ferr, err)
}

// readPL reads a .pl, or returns nothing for one that is not there.
func readPL(path string) pl.Doc {
	b, err := os.ReadFile(path)
	if err != nil {
		return pl.Doc{}
	}
	return pl.ParsePL(string(b))
}

// playlistID names the directory a playlist's tracks are kept in: its id,
// where the URL carries one as list=, and a hash of the URL otherwise.
func playlistID(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		if id := u.Query().Get("list"); id != "" && fileName(id) == id {
			return id
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(raw))
	return fmt.Sprintf("%08x", h.Sum32())
}

// copyIn puts an MP3 into the show as it is.
func (o *addOpts) copyIn(src, dest string) ([]string, error) {
	if same(src, dest) {
		o.sw.say("%s: in the show already", src)
		return nil, nil
	}
	if exists(dest) && !o.sw.force {
		o.sw.say("%s: there already, left alone (-f copies it again)", dest)
		return nil, nil
	}
	if o.sw.dry {
		o.sw.say("would copy %s into %s", src, o.show)
		return nil, nil
	}
	if err := copyFile(src, dest); err != nil {
		return nil, err
	}
	return []string{dest}, nil
}

// besides are the files an episode may have beside it, which a file added
// from the disk brings along: its .pl, its art and its transcript.
var besides = []string{".pl", ".jpg", ".png", ".srt", ".vtt"}

// bring copies what lies beside src under its name to beside the episode
// made of it, leaving alone what the episode has already.
func (o *addOpts) bring(src, episode string) error {
	if o.sw.dry {
		return nil
	}
	for _, ext := range besides {
		from, to := stem(src)+ext, stem(episode)+ext
		if !exists(from) || exists(to) && !o.sw.force || same(from, to) {
			continue
		}
		if err := copyFile(from, to); err != nil {
			return err
		}
	}
	return nil
}

// after gives a show that is new its fm.conf template, and transcribes the
// new episodes with -hear or says how to.
func (o *addOpts) after(ctx context.Context, added []string, fresh bool) error {
	lib, err := library.Open(o.show, library.LoadConfig())
	if err != nil {
		return err
	}
	shows, err := lib.Shows()
	if err != nil || len(shows) != 1 {
		return err
	}
	s := shows[0]
	conf := filepath.Join(s.Dir, library.ShowConfig)
	if fresh && !exists(conf) {
		if err := os.WriteFile(conf, configTemplate(s), 0o644); err != nil {
			return err
		}
		o.sw.say("%s: a template of the show's settings, to fill in", conf)
	}
	// An episode that came with its transcript has it.
	var todo []string
	for _, p := range added {
		if !exists(stem(p)+".srt") && !exists(stem(p)+".vtt") {
			todo = append(todo, p)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	hear := []string{"hear"}
	if s.Settings.Speech != "" {
		hear = append(hear, "-l", s.Settings.Speech)
	}
	// ai hear writes the transcript of a file alone to standard output, and
	// those of several beside each: one episode is given its .srt by name.
	if len(todo) == 1 {
		hear = append(hear, "-o", stem(todo[0])+".srt")
	}
	if !o.hear {
		o.sw.say("to transcribe: ai %s", shellLine(append(hear, todo...)))
		return nil
	}
	if o.sw.quiet {
		hear = append(hear, "-q")
	}
	bin, err := exec.LookPath("ai")
	if err != nil {
		return errors.New("ai is not installed, and -hear needs it: " +
			"go install github.com/assanoff/cmd/ai@latest")
	}
	cmd := exec.CommandContext(ctx, bin, append(hear, todo...)...)
	// Standard output carries the episodes; what ai writes is progress here.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ai hear failed (%v)", err)
	}
	return nil
}

// media runs a command of media (github.com/assanoff/cmd/media) with -f, -n
// and -q as fm has them, its progress and errors on standard error, and
// returns the paths it printed: what it wrote.
func (o *addOpts) media(ctx context.Context, args ...string) ([]string, error) {
	bin, err := exec.LookPath("media")
	if err != nil {
		return nil, errors.New("media is not installed, and add needs it: " +
			"go install github.com/assanoff/cmd/media@latest")
	}
	line := []string{args[0]}
	for _, f := range []struct {
		on   bool
		flag string
	}{{o.sw.force, "-f"}, {o.sw.dry, "-n"}, {o.sw.quiet, "-q"}} {
		if f.on {
			line = append(line, f.flag)
		}
	}
	cmd := exec.CommandContext(ctx, bin, append(line, args[1:]...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	var paths []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if p := strings.TrimSpace(sc.Text()); p != "" {
			paths = append(paths, p)
		}
	}
	if err != nil {
		return paths, fmt.Errorf("media %s failed (%v)", args[0], err)
	}
	return paths, nil
}

// fileName makes a title into a name every system takes: what Windows
// refuses in a name becomes a space, and trailing dots go. media mix names
// its file by --title the same way.
func fileName(title string) string {
	s := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
	return strings.TrimRight(strings.Join(strings.Fields(s), " "), ". ")
}

// shellLine quotes what a shell would split or expand.
func shellLine(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = a
		if a == "" || strings.ContainsAny(a, " \t'\"\\$`!&|;<>()[]{}*?#~") {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func hasMP3(dir string) bool {
	found, _ := filepath.Glob(filepath.Join(dir, "*.mp3"))
	return len(found) > 0
}

func stem(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// same reports whether two paths name one file.
func same(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// copyFile copies src to dest through a file beside it, renamed into place,
// so dest is whole or not there. The copy is dated now: a feed dates an
// episode by its file, and an episode added is a new one.
func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".fm-*"+filepath.Ext(dest))
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
