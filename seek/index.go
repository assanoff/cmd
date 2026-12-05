// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/assanoff/cmd/seek/internal/index"
	"github.com/assanoff/cmd/seek/internal/srt"
)

// The passages a transcript is cut into; see index.Windows. A minute is a
// thought, and what a person searching remembers; the overlap keeps a remark
// on an edge whole in one of the two.
const (
	window  = time.Minute
	overlap = 15 * time.Second
)

// pinSpan is the size of the pieces a transcript is also cut into, and so how
// close to a remark a hit lands; see index.Search. A cue alone is often half a
// sentence, too little to compare with a query; ten seconds is a sentence or
// two. The pieces do not overlap, so each remark is in exactly one.
const pinSpan = 10 * time.Second

// mediaExts are the files a directory contributes: what ai hear transcribes.
// A file named on the command line is indexed whatever it is called.
const mediaExts = "mp3,mp4,wav,m4a,flac,ogg,opus,mkv,avi,mov,wmv,flv,webm,m4v,mpg,mpeg,aac"

// transcriptExts are the transcripts looked for beside a media file, in order.
var transcriptExts = []string{".srt", ".vtt"}

func indexCommand() *command {
	f := newFlags("index")
	var (
		recursive, force, dry, quiet bool
		exts                         string
	)
	f.boolVar(&recursive, "r", "recursive", "descend into subdirectories of directory arguments")
	f.boolVar(&force, "f", "force", "index again the files that are indexed and unchanged")
	f.boolVar(&dry, "n", "dry-run", "say what would be indexed, change nothing")
	f.boolVar(&quiet, "q", "quiet", "report nothing but errors")
	f.stringVar(&exts, "", "ext", "LIST", mediaExts, "media extensions a directory contributes")

	return &command{
		name:  "index",
		usage: "[-r] [-f] [-n] [-q] [--ext list] [path ...]",
		short: "index the transcripts beside media files",
		flags: f,
		run: func(ctx context.Context, args []string) error {
			r := &indexRun{
				recursive: recursive, force: force, dry: dry, quiet: quiet,
				exts: extSet(exts),
			}
			return r.run(ctx, args)
		},
	}
}

// indexRun is one seek index.
type indexRun struct {
	recursive, force, dry, quiet bool
	exts                         map[string]bool

	root string
	idx  *index.Index
	emb  *embedder
}

// todo is a media file with a transcript to index.
type todo struct {
	media, transcript string // relative to the root
	info              os.FileInfo
}

func (r *indexRun) run(ctx context.Context, args []string) error {
	root, ok := findRoot(".")
	if !ok {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		root = wd
	}
	r.root = root
	if len(args) == 0 {
		args = []string{root}
	}

	found, err := r.collect(args)
	if err != nil {
		return err
	}

	isNew := !ok
	if !isNew || !r.dry {
		idx, err := index.Open(indexPath(root))
		if err != nil {
			return err
		}
		defer func() { _ = idx.Close() }()
		r.idx = idx
		if !ok {
			say(r.quiet, "new index in %s", filepath.Join(root, dotSeek))
		}
	}

	todo, err := r.pending(ctx, found.todo)
	if err != nil {
		return err
	}
	vectors, err := r.vectors(ctx)
	if err != nil {
		return err
	}

	if r.dry {
		_, _ = fmt.Fprintf(stdout, "index   %s\n", indexPath(root))
		_, _ = fmt.Fprintf(stdout, "vectors %s\n", vectors)
		for _, t := range todo {
			_, _ = fmt.Fprintf(stdout, "%s <- %s\n", t.media, t.transcript)
		}
		for _, m := range found.bare {
			_, _ = fmt.Fprintf(stdout, "%s: no transcript\n", m)
		}
		_, _ = fmt.Fprintf(stdout, "%d file(s) to index\n", len(todo))
		return nil
	}

	var failed bool
	for _, t := range todo {
		if err := r.one(ctx, t); err != nil {
			if ctx.Err() != nil {
				return err
			}
			_, _ = fmt.Fprintf(stderr, "seek index: %s: %v\n", t.media, err)
			failed = true
			// A model that cannot be loaded will not load for the next file
			// either.
			if r.emb == nil || r.emb.done {
				break
			}
		}
	}
	if r.emb != nil {
		if err := r.emb.close(); err != nil {
			say(r.quiet, "%v", err)
		}
	}

	if n := len(found.bare); n > 0 {
		say(r.quiet, "%d media file(s) have no transcript beside them yet; ai hear makes them", n)
	}
	if failed || len(found.named) > 0 {
		for _, m := range found.named {
			_, _ = fmt.Fprintf(stderr, "seek index: %s: no transcript beside it (%s)\n",
				m, strings.Join(transcriptExts, ", "))
		}
		return errors.New("one or more files were not indexed")
	}
	return nil
}

// found is what the arguments came to.
type found struct {
	todo  []todo
	bare  []string // media found in a directory with no transcript beside
	named []string // media named outright with none: that one is an error
}

// collect resolves the arguments to media files and their transcripts.
func (r *indexRun) collect(args []string) (found, error) {
	var out found
	seen := map[string]bool{}
	add := func(path string, named bool) error {
		rp, err := rel(r.root, path)
		if err != nil {
			return err
		}
		if seen[rp] {
			return nil
		}
		seen[rp] = true

		t, ok := r.transcript(path)
		switch {
		case ok:
			info, err := os.Stat(t)
			if err != nil {
				return err
			}
			tr, err := rel(r.root, t)
			if err != nil {
				return err
			}
			out.todo = append(out.todo, todo{media: rp, transcript: tr, info: info})
		case named:
			out.named = append(out.named, rp)
		default:
			out.bare = append(out.bare, rp)
		}
		return nil
	}

	for _, arg := range args {
		if _, err := rel(r.root, arg); err != nil {
			return out, err
		}
		fi, err := os.Stat(arg)
		if err != nil {
			return out, err
		}
		if !fi.IsDir() {
			if err := add(arg, true); err != nil {
				return out, err
			}
			continue
		}
		err = filepath.WalkDir(arg, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			hidden := p != arg && strings.HasPrefix(d.Name(), ".")
			if d.IsDir() {
				if p != arg && (!r.recursive || hidden) {
					return fs.SkipDir
				}
				return nil
			}
			if hidden || !r.exts[extOf(p)] {
				return nil
			}
			return add(p, false)
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// transcript finds the transcript ai hear left beside a media file.
func (r *indexRun) transcript(media string) (string, bool) {
	base := strings.TrimSuffix(media, filepath.Ext(media))
	for _, ext := range transcriptExts {
		if fi, err := os.Stat(base + ext); err == nil && !fi.IsDir() {
			return base + ext, true
		}
	}
	return "", false
}

// pending drops the files indexed already from the transcript they have now,
// which is what makes running index again over a growing tree cheap.
func (r *indexRun) pending(ctx context.Context, all []todo) ([]todo, error) {
	if r.force || r.idx == nil {
		return all, nil
	}
	var out []todo
	for _, t := range all {
		m, ok, err := r.idx.Lookup(ctx, t.media)
		if err != nil {
			return nil, err
		}
		if ok && m.Transcript == t.transcript && m.Size == t.info.Size() && m.ModTime.Equal(t.info.ModTime()) {
			continue
		}
		out = append(out, t)
	}
	if skipped := len(all) - len(out); skipped > 0 {
		say(r.quiet, "%d file(s) indexed and unchanged (-f indexes them again)", skipped)
	}
	return out, nil
}

// vectors decides where the vectors come from, and says so.
//
// An index with vectors keeps its model: the embedder is asked for that one,
// whatever the embed role says today. An index of words alone stays one. A new
// index takes vectors when there is an embedder, and is of words alone when
// SEEK_EMBED is set to nothing.
func (r *indexRun) vectors(ctx context.Context) (string, error) {
	var model string
	isNew := true
	if r.idx != nil {
		var err error
		if model, _, err = r.idx.Model(ctx); err != nil {
			return "", err
		}
		if isNew, err = r.idx.Empty(ctx); err != nil {
			return "", err
		}
	}
	argv := embedCommand()
	switch {
	case !isNew && model == "":
		return "none: the index holds words alone", nil
	case model != "" && len(argv) == 0:
		return "", usagef("the index holds vectors of %s, and %s is empty", model, embedEnv)
	case len(argv) == 0:
		return "none: " + embedEnv + " is empty, so words alone", nil
	}

	desc := strings.Join(argv, " ")
	if model != "" {
		desc += " -m " + model
	}
	if r.dry {
		return desc, nil
	}
	e, err := startEmbedder(ctx, argv, model, false, r.quiet)
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("%w; install ai, or set %s= for an index of words alone", err, embedEnv)
	}
	if err != nil {
		return "", err
	}
	r.emb = e
	return desc, nil
}

// one indexes one file.
func (r *indexRun) one(ctx context.Context, t todo) error {
	text, err := os.ReadFile(abs(r.root, t.transcript))
	if err != nil {
		return err
	}
	var segs []index.Segment
	for _, c := range srt.Parse(string(text)) {
		segs = append(segs, index.Segment{Start: c.Start, End: c.End, Text: c.Text})
	}
	passages := index.Windows(segs, window, overlap)
	if len(passages) == 0 {
		return fmt.Errorf("%s has no timed speech", t.transcript)
	}
	pieces := index.Windows(segs, pinSpan, 0)

	var model string
	if r.emb != nil {
		// One call for both, so a short file fills a batch rather than two
		// half ones.
		all := slices.Concat(passages, pieces)
		texts := make([]string, len(all))
		for i, c := range all {
			texts[i] = c.Text
		}
		vecs, err := r.emb.embed(texts)
		if err != nil {
			return err
		}
		for i := range passages {
			passages[i].Vec = vecs[i]
		}
		for i := range pieces {
			pieces[i].Vec = vecs[len(passages)+i]
		}
		model = r.emb.model
	}

	m := index.Media{
		Path:       t.media,
		Title:      title(t.media),
		Transcript: t.transcript,
		Size:       t.info.Size(),
		ModTime:    t.info.ModTime(),
		Duration:   segs[len(segs)-1].End,
	}
	if err := r.idx.Put(ctx, m, segs, passages, pieces, model); err != nil {
		return err
	}
	say(r.quiet, "%s: %d passages, %s", t.media, len(passages), clock(m.Duration))
	return nil
}

// extOf is a path's extension as --ext spells it: lower case, no dot.
func extOf(p string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(p), "."))
}

func extSet(list string) map[string]bool {
	set := map[string]bool{}
	for ext := range strings.SplitSeq(list, ",") {
		if ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), ".")); ext != "" {
			set[ext] = true
		}
	}
	return set
}
