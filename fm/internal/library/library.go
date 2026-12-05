// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package library reads a directory of shows as podcasts, with no database.
//
// A show is a directory of episodes; an episode is an MP3 file and the files
// beside it with the same base name:
//
//	gta3/                    the show
//	  fm.conf                its settings: TITLE=, AUTHOR=, ...
//	  cover.jpg              its art
//	  Chatterbox_FM.mp3      an episode
//	  Chatterbox_FM.pl       its title, description and chapters
//	  Chatterbox_FM.jpg      its art
//	  Chatterbox_FM.srt      its transcript
//
// Everything but the audio is optional. The root is either one show, when it
// holds MP3 files itself, or a shelf of them, one per subdirectory; a
// directory whose name starts with "." or "_" is never a show.
//
// Reading is cheap enough to do on every request, which is what keeps the
// files the only truth: a listing of the directory says whether anything
// changed, and a show is read again only when something did.
package library

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/assanoff/cmd/fm/internal/mp3"
	"github.com/assanoff/cmd/fm/internal/pl"
)

// ErrNotFound is returned for a show or an episode the library does not hold.
var ErrNotFound = errors.New("not found")

// Show is one podcast. A Show is a snapshot: it is never changed once built,
// so it can be shared between requests without locking.
type Show struct {
	Name     string // the directory's name, which is also its URL segment
	Dir      string
	Settings Settings
	Cover    string // "cover.jpg" or "cover.png", or empty
	CoverMod time.Time
	Episodes []*Episode
	Updated  time.Time // the newest modification among its files
	Sig      uint64    // changes whenever any of its files does
}

// Episode is one audio file and what lies beside it.
type Episode struct {
	Base        string // the file name without extension: the episode's id
	Audio       string // the audio file's name
	Size        int64
	Published   time.Time // the audio file's own date
	Duration    time.Duration
	Title       string
	Description string
	Chapters    []Chapter
	Image       string // "<base>.jpg" or "<base>.png", or empty
	ImageMod    time.Time
	Transcripts []Transcript // timed ones first
}

// Chapter is a tracklist entry with its end worked out.
type Chapter struct {
	pl.Chapter
	End time.Duration
}

// Transcript is a sibling file holding what was said.
type Transcript struct {
	File string
	Type string // the MIME type a feed announces it with
}

// Timed reports whether the transcript carries times, which is what lets a
// player follow it.
func (t Transcript) Timed() bool {
	return t.Type == "text/vtt" || t.Type == "application/x-subrip"
}

// Episode returns the episode with the given base name.
func (s *Show) Episode(base string) (*Episode, error) {
	for _, e := range s.Episodes {
		if e.Base == base {
			return e, nil
		}
	}
	return nil, fmt.Errorf("episode %q of %s: %w", base, s.Name, ErrNotFound)
}

// Duration is the length of all the show's episodes together.
func (s *Show) Duration() time.Duration {
	var d time.Duration
	for _, e := range s.Episodes {
		d += e.Duration
	}
	return d
}

// Timed returns the first transcript that carries times, if any.
func (e *Episode) Timed() (Transcript, bool) {
	for _, t := range e.Transcripts {
		if t.Timed() {
			return t, true
		}
	}
	return Transcript{}, false
}

// transcriptTypes lists what counts as a transcript, the timed formats first.
var transcriptTypes = []struct{ ext, mime string }{
	{".vtt", "text/vtt"},
	{".srt", "application/x-subrip"},
	{".txt", "text/plain"},
	{".html", "text/html"},
	{".htm", "text/html"},
	{".md", "text/markdown"},
}

// Library is a root directory of shows.
type Library struct {
	root string
	cfg  Config

	mu     sync.Mutex
	shows  map[string]*Show
	probes map[string]probe
}

// probe is a remembered audio duration, valid while the file is unchanged.
type probe struct {
	size     int64
	mod      time.Time
	duration time.Duration
}

// Open returns the library rooted at dir.
func Open(dir string, cfg Config) (*Library, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	return &Library{
		root:   abs,
		cfg:    cfg,
		shows:  map[string]*Show{},
		probes: map[string]probe{},
	}, nil
}

// Root is the library's directory.
func (l *Library) Root() string { return l.root }

// Shows returns every show, ordered by title.
func (l *Library) Shows() ([]*Show, error) {
	dirs, err := l.showDirs()
	if err != nil {
		return nil, err
	}
	var out []*Show
	for _, dir := range dirs {
		s, err := l.load(dir)
		if err != nil {
			return nil, err
		}
		if s != nil {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b *Show) int {
		return cmp.Compare(strings.ToLower(a.Settings.Title),
			strings.ToLower(b.Settings.Title))
	})
	return out, nil
}

// Show returns the show with the given name.
func (l *Library) Show(name string) (*Show, error) {
	missing := fmt.Errorf("show %q: %w", name, ErrNotFound)
	if hasEpisodes(l.root) {
		if name != filepath.Base(l.root) {
			return nil, missing
		}
		return l.load(l.root)
	}
	if !validName(name) {
		return nil, missing
	}
	s, err := l.load(filepath.Join(l.root, name))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && s == nil) {
		return nil, missing
	}
	return s, err
}

// showDirs lists the directories that are shows: the root itself, or its
// subdirectories.
func (l *Library) showDirs() ([]string, error) {
	if hasEpisodes(l.root) {
		return []string{l.root}, nil
	}
	entries, err := os.ReadDir(l.root)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && validName(e.Name()) {
			dirs = append(dirs, filepath.Join(l.root, e.Name()))
		}
	}
	return dirs, nil
}

// validName rejects what can never name a show: hidden and parked
// directories, and anything that is not a single path segment.
func validName(name string) bool {
	return name != "" && !strings.ContainsAny(name, `/\`) &&
		!strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_")
}

func hasEpisodes(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && isAudio(e.Name()) {
			return true
		}
	}
	return false
}

func isAudio(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".mp3")
}

// load returns the show in dir, read again only if a file in it changed. A
// directory without episodes is not a show, and load returns nil for it.
func (l *Library) load(dir string) (*Show, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := map[string]fs.FileInfo{}
	h := fnv.New64a()
	audio := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // gone between the listing and now
		}
		files[e.Name()] = info
		// A hash never fails to take a write.
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00%d\x00", e.Name(), info.Size(),
			info.ModTime().UnixNano())
		if isAudio(e.Name()) {
			audio++
		}
	}
	if audio == 0 {
		return nil, nil
	}
	sig := h.Sum64()

	name := filepath.Base(dir)
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.shows[name]; s != nil && s.Sig == sig && s.Dir == dir {
		return s, nil
	}
	s := l.build(dir, name, files)
	s.Sig = sig
	l.shows[name] = s
	return s, nil
}

// build reads a show from the listing of its directory. Callers hold l.mu.
func (l *Library) build(dir, name string, files map[string]fs.FileInfo) *Show {
	s := &Show{Name: name, Dir: dir, Settings: l.cfg.settings(dir, name)}
	for _, c := range []string{"cover.jpg", "cover.png"} {
		if info, ok := files[c]; ok {
			s.Cover, s.CoverMod = c, info.ModTime()
			break
		}
	}
	for fname, info := range files {
		if info.ModTime().After(s.Updated) {
			s.Updated = info.ModTime()
		}
		if !isAudio(fname) {
			continue
		}
		s.Episodes = append(s.Episodes, l.episode(dir, fname, info, files))
	}
	sortEpisodes(s.Episodes, s.Settings.Order)
	return s
}

func (l *Library) episode(dir, audio string, info fs.FileInfo,
	files map[string]fs.FileInfo,
) *Episode {
	base := strings.TrimSuffix(audio, filepath.Ext(audio))
	e := &Episode{
		Base:      base,
		Audio:     audio,
		Size:      info.Size(),
		Published: info.ModTime(),
		Duration:  l.duration(filepath.Join(dir, audio), info),
		Title:     base,
	}
	if _, ok := files[base+".pl"]; ok {
		if b, err := os.ReadFile(filepath.Join(dir, base+".pl")); err == nil {
			doc := pl.ParsePL(string(b))
			e.Title = cmp.Or(doc.Title, base)
			e.Description = doc.Description
			e.Chapters = chapters(doc.Chapters, e.Duration)
		}
	}
	for _, ext := range []string{".jpg", ".png"} {
		if img, ok := files[base+ext]; ok {
			e.Image, e.ImageMod = base+ext, img.ModTime()
			break
		}
	}
	for _, t := range transcriptTypes {
		if _, ok := files[base+t.ext]; ok {
			e.Transcripts = append(e.Transcripts,
				Transcript{File: base + t.ext, Type: t.mime})
		}
	}
	return e
}

// chapters puts the tracklist in order and gives each chapter its end: the
// start of the next, or the end of the episode.
func chapters(list []pl.Chapter, total time.Duration) []Chapter {
	kept, _ := pl.Order(list)
	out := make([]Chapter, len(kept))
	for i, c := range kept {
		end := total
		if i+1 < len(kept) {
			end = kept[i+1].Start
		}
		out[i] = Chapter{Chapter: c, End: max(end, c.Start)}
	}
	return out
}

func sortEpisodes(eps []*Episode, order string) {
	byName := func(a, b *Episode) int { return cmp.Compare(a.Base, b.Base) }
	slices.SortFunc(eps, func(a, b *Episode) int {
		switch order {
		case "name":
			return byName(a, b)
		case "oldest":
			return cmp.Or(a.Published.Compare(b.Published), byName(a, b))
		default:
			return cmp.Or(b.Published.Compare(a.Published), byName(a, b))
		}
	})
}

// duration reads how long an episode plays, from its headers, and remembers
// it while the file stays the same size and age. A file the headers do not
// explain is asked of ffprobe, and failing that estimated from its size.
// Callers hold l.mu.
func (l *Library) duration(path string, info fs.FileInfo) time.Duration {
	if p, ok := l.probes[path]; ok && p.size == info.Size() &&
		p.mod.Equal(info.ModTime()) {
		return p.duration
	}
	d, err := mp3.Duration(path)
	if err != nil || d <= 0 {
		d = ffprobe(path)
	}
	if d <= 0 {
		d = time.Duration(info.Size() * 8 * int64(time.Second) / 192000)
	}
	l.probes[path] = probe{size: info.Size(), mod: info.ModTime(), duration: d}
	return d
}

func ffprobe(path string) time.Duration {
	out, err := exec.Command("ffprobe", "-v", "quiet",
		"-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}
