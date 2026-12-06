// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
)

type audioOpts struct {
	out       outFlags
	recursive bool
	jobs      int
	sw        switches
}

func audioCommand() *command {
	f := newFlags("audio")
	var o audioOpts
	o.out.register(f)
	f.boolVar(&o.recursive, "r", "recursive", "descend into directories")
	f.intVar(&o.jobs, "j", "jobs", "n", defaultJobs(), "files to work on at once")
	o.sw.register(f, "extract again although the .mp3 is there")
	return &command{
		name:  "audio",
		usage: "[-o file | -d dir] [-r] [-j n] [-f] [-n] [-q] <video|dir>...",
		short: "Take the sound out of videos, as MP3 beside them",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 {
				return usagef("audio takes videos or directories")
			}
			ins, err := collect(args, videoExts, o.recursive)
			if err != nil {
				return err
			}
			if len(ins) == 0 {
				return fmt.Errorf("no videos in %s", strings.Join(args, ", "))
			}
			if err := o.out.check(ins, false); err != nil {
				return err
			}
			jobs := make([]job, len(ins))
			for i, in := range ins {
				base := filepath.Base(in.path)
				name := strings.TrimSuffix(base, filepath.Ext(base)) + ".mp3"
				jobs[i] = job{src: in.path, dest: o.out.dest(in, name)}
			}
			return batch(jobs, o.jobs, &o.sw, o.extract)
		},
	}
}

func (o *audioOpts) extract(j job) (bool, error) {
	name := filepath.Base(j.src)
	switch {
	case samePath(j.src, j.dest):
		return false, fmt.Errorf("is an MP3 already")
	case !o.sw.force && exists(j.dest):
		o.sw.say("%s: %s is there already", name, j.dest)
		return false, nil
	case o.sw.dry:
		o.sw.say("%s: would extract into %s", name, j.dest)
		return false, nil
	}
	o.sw.say("%s: extracting", name)
	err := place(j.dest, func(tmp string) error { return ffmpeg.ToMP3(j.src, tmp) })
	return err == nil, err
}
