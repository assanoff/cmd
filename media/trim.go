// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
)

// silenceWindow is how much of a file trim listens to for the silence it
// opens with.
const silenceWindow = 10 * time.Minute

type trimOpts struct {
	out       outFlags
	inPlace   bool
	suffix    string
	noise     string
	shortest  float64
	recursive bool
	jobs      int
	sw        switches
}

func trimCommand() *command {
	f := newFlags("trim")
	var o trimOpts
	o.out.register(f)
	f.boolVar(&o.inPlace, "i", "in-place", "replace each file, keeping the original as .bkp")
	f.stringVar(&o.suffix, "", "suffix", "text", "",
		`added to the name of a result beside its source (default "-trim")`)
	f.stringVar(&o.noise, "", "threshold", "dB", "-40dB", "anything quieter is silence")
	f.floatVar(&o.shortest, "", "min", "seconds", 0.5, "the shortest silence worth cutting")
	f.boolVar(&o.recursive, "r", "recursive", "descend into directories")
	f.intVar(&o.jobs, "j", "jobs", "n", defaultJobs(), "files to work on at once")
	o.sw.register(f, "cut again although the result is there")
	return &command{
		name: "trim",
		usage: "[-o file | -d dir | -i] [--suffix text] [--threshold dB] [--min seconds] " +
			"[-r] [-j n] [-f] [-n] [-q] <audio|dir>...",
		short: "Cut the silence off the start of audio files, without re-encoding",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 {
				return usagef("trim takes audio files or directories")
			}
			if o.shortest <= 0 {
				return usagef("--min is a length in seconds, above 0")
			}
			ins, err := collect(args, audioExts, o.recursive)
			if err != nil {
				return err
			}
			if len(ins) == 0 {
				return fmt.Errorf("no audio files in %s", strings.Join(args, ", "))
			}
			if err := o.out.check(ins, o.inPlace); err != nil {
				return err
			}
			jobs := make([]job, len(ins))
			for i, in := range ins {
				jobs[i] = job{src: in.path, dest: o.dest(in)}
			}
			return batch(jobs, o.jobs, &o.sw, o.trim)
		},
	}
}

// dest is where the trimmed in goes. Beside its source it takes a suffix,
// "-trim" unless --suffix says otherwise; written elsewhere it keeps its
// name, and with -i it is its source.
func (o *trimOpts) dest(in input) string {
	if o.inPlace {
		return in.path
	}
	base := filepath.Base(in.path)
	ext := filepath.Ext(base)
	suffix := o.suffix
	if suffix == "" && o.out.output == "" && o.out.dir == "" {
		suffix = "-trim"
	}
	return o.out.dest(in, strings.TrimSuffix(base, ext)+suffix+ext)
}

// trim does one file. A file with nothing to cut is left alone beside its
// source, where a copy would only be clutter, but copied as it is to -o or
// -d: whatever reads that directory next, mix for one, expects every file in
// it.
func (o *trimOpts) trim(j job) (bool, error) {
	name := filepath.Base(j.src)
	inPlace := samePath(j.src, j.dest)
	if !inPlace && !o.sw.force && exists(j.dest) {
		o.sw.say("%s: %s is there already", name, j.dest)
		return false, nil
	}
	shortest := time.Duration(o.shortest * float64(time.Second))
	at, err := ffmpeg.LeadingSilence(j.src, o.noise, shortest, silenceWindow)
	if err != nil {
		return false, err
	}
	aside := o.out.output == "" && o.out.dir == ""
	switch {
	case at == 0 && (inPlace || aside):
		o.sw.say("%s: nothing to cut", name)
		return false, nil
	case o.sw.dry && at == 0:
		o.sw.say("%s: nothing to cut, would copy it to %s", name, j.dest)
		return false, nil
	case o.sw.dry:
		o.sw.say("%s: would cut %.1fs, into %s", name, at.Seconds(), j.dest)
		return false, nil
	case at == 0:
		o.sw.say("%s: nothing to cut, copied as it is", name)
		return true, place(j.dest, copyFile(j.src))
	}
	cut := func(tmp string) error { return ffmpeg.Cut(j.src, tmp, at) }
	if inPlace {
		err = replace(j.src, cut)
	} else {
		err = place(j.dest, cut)
	}
	if err != nil {
		return false, err
	}
	o.sw.say("%s: cut %.1fs", name, at.Seconds())
	return true, nil
}

// replace writes path over itself, keeping the original as path.bkp, and
// keeping its date: a feed dates an episode by its file, and an episode with
// a second of silence less is not a new one. The first original is kept: a
// .bkp already there is never written over by one that was cut before.
func replace(path string, fill func(tmp string) error) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return place(path, func(tmp string) error {
		if err := fill(tmp); err != nil {
			return err
		}
		if bkp := path + ".bkp"; !exists(bkp) {
			if err := copyFile(path)(bkp); err != nil {
				return err
			}
		}
		return os.Chtimes(tmp, time.Time{}, info.ModTime())
	})
}

// samePath reports whether a and b name one file, which on Windows and macOS
// they may do in different cases.
func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}
