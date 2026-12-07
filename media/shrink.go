// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/assanoff/cmd/media/internal/ffmpeg"
	"github.com/assanoff/cmd/media/internal/trash"
)

// toTrash puts a file replaced with -i into the trash; a test swaps it.
var toTrash = trash.Put

// enough is the share of its source a result may keep and still count as
// smaller: a video that shrinks by less is left as it was.
const enough = 0.9

type shrinkOpts struct {
	out       outFlags
	inPlace   bool
	height    int
	recursive bool
	jobs      int
	sw        switches

	probed map[string]probed // by source path, read-only once the batch runs

	mu            sync.Mutex
	shrunk        int
	before, after int64
}

type probed struct {
	v   ffmpeg.Video
	err error
}

func shrinkCommand() *command {
	f := newFlags("shrink")
	var o shrinkOpts
	o.out.register(f)
	f.boolVar(&o.inPlace, "i", "in-place", "replace each video, the original into the trash")
	f.intVar(&o.height, "", "height", "lines", 720,
		"the most lines a result has; a video with fewer keeps them")
	f.boolVar(&o.recursive, "r", "recursive", "descend into directories")
	// Two at once get a third more out of the graphics chip than one; four,
	// hardly more than two.
	f.intVar(&o.jobs, "j", "jobs", "n", 2, "videos to work on at once")
	o.sw.register(f, "shrink what is small already, or whose result is there")
	return &command{
		name: "shrink",
		usage: "[-o file | -d dir | -i] [--height lines] [-r] [-j n] [-f] [-n] [-q] " +
			"<video|dir>...",
		short: "Make videos small: HEVC at 720p, on the graphics chip where there is one",
		flags: f,
		run: func(_ context.Context, args []string) error {
			if len(args) == 0 {
				return usagef("shrink takes videos or directories")
			}
			if o.height < 144 {
				return usagef("--height is the most lines a result has, 144 at least")
			}
			return o.run(args)
		},
	}
}

func (o *shrinkOpts) run(args []string) error {
	ins, err := collect(args, videoExts, o.recursive)
	if err != nil {
		return err
	}
	if len(ins) == 0 {
		return fmt.Errorf("no videos in %s", strings.Join(args, ", "))
	}
	if err := o.out.check(ins, o.inPlace); err != nil {
		return err
	}
	// Every video is read first: what is small already is known before the
	// first one is encoded, and so is where each result goes.
	probes := make([]probed, len(ins))
	_ = each(len(ins), func(i int) error {
		probes[i].v, probes[i].err = ffmpeg.ProbeVideo(ins[i].path)
		return nil
	})
	o.probed = make(map[string]probed, len(ins))
	jobs := make([]job, len(ins))
	for i, in := range ins {
		o.probed[in.path] = probes[i]
		jobs[i] = job{src: in.path, dest: o.dest(in, probes[i].v)}
	}
	err = batch(jobs, o.jobs, &o.sw, o.shrink)
	if o.shrunk > 0 {
		o.sw.say("%s: %s → %s, %.0f%% less", count(o.shrunk, "video"),
			human(o.before), human(o.after), 100-100*float64(o.after)/float64(o.before))
	}
	return err
}

// dest is where the result of in goes. Beside its source it takes the
// suffix "-small"; elsewhere, or in place, it keeps its name, as an MP4. A
// video small already that goes to -o or -d keeps its own extension, being
// copied there as it is.
func (o *shrinkOpts) dest(in input, v ffmpeg.Video) string {
	base := filepath.Base(in.path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	switch {
	case o.inPlace:
		return filepath.Join(filepath.Dir(in.path), stem+".mp4")
	case o.out.output == "" && o.out.dir == "":
		return filepath.Join(filepath.Dir(in.path), stem+"-small.mp4")
	case v.Small(o.height) && !o.sw.force:
		return o.out.dest(in, base)
	}
	return o.out.dest(in, stem+".mp4")
}

// errNoGain is a result that came out no smaller than its source allows.
var errNoGain = errors.New("no smaller")

func (o *shrinkOpts) shrink(j job) (bool, error) {
	name := filepath.Base(j.src)
	p := o.probed[j.src]
	if p.err != nil {
		return false, p.err
	}
	v := p.v
	aside := !o.inPlace && o.out.output == "" && o.out.dir == ""
	switch {
	case o.inPlace && !samePath(j.src, j.dest) && exists(j.dest):
		return false, fmt.Errorf("%s is there already, and would be written over", j.dest)
	case !o.inPlace && !o.sw.force && exists(j.dest):
		o.sw.say("%s: %s is there already", name, j.dest)
		return false, nil
	case v.Small(o.height) && !o.sw.force && (o.inPlace || aside):
		o.sw.say("%s: small already, %dp %s", name, v.Height, v.Codec)
		return false, nil
	case v.Small(o.height) && !o.sw.force && o.sw.dry:
		o.sw.say("%s: small already, would copy it to %s", name, j.dest)
		return false, nil
	case v.Small(o.height) && !o.sw.force:
		o.sw.say("%s: small already, copied as it is", name)
		return true, place(j.dest, copyFile(j.src))
	case o.sw.dry:
		o.sw.say("%s: would shrink %dp %s into %s", name, v.Height, v.Codec, j.dest)
		return false, nil
	}

	o.sw.say("%s: shrinking %s, %dp %s", name, human(v.Size), v.Height, v.Codec)
	start := time.Now()
	var used string
	var size int64
	encode := func(tmp string) error {
		var err error
		if used, err = ffmpeg.Shrink(j.src, tmp, v, o.height); err != nil {
			return err
		}
		fi, err := os.Stat(tmp)
		if err != nil {
			return err
		}
		if size = fi.Size(); float64(size) > enough*float64(v.Size) {
			return errNoGain
		}
		return nil
	}
	var err error
	if o.inPlace {
		err = o.replace(j, encode)
	} else {
		err = place(j.dest, encode)
	}
	if errors.Is(err, errNoGain) {
		pct := 100 * float64(size) / float64(v.Size)
		if aside || o.inPlace {
			o.sw.say("%s: would not shrink, %.0f%% of its size: left as it is", name, pct)
			return false, nil
		}
		o.sw.say("%s: would not shrink, %.0f%% of its size: copied as it is", name, pct)
		return true, place(j.dest, copyFile(j.src))
	}
	if err != nil {
		return false, err
	}
	o.sw.say("%s: %s → %s with %s in %s", name, human(v.Size), human(size), used,
		time.Since(start).Round(time.Second))
	o.mu.Lock()
	o.shrunk++
	o.before += v.Size
	o.after += size
	o.mu.Unlock()
	return true, nil
}

// replace writes the result of j over its source, which goes to the trash
// rather than beside it as a .bkp: kept beside, the original would keep the
// very space shrinking is for. The result keeps the source's date, which a
// course or a feed is ordered by.
func (o *shrinkOpts) replace(j job, encode func(tmp string) error) error {
	info, err := os.Stat(j.src)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(j.dest), ".media-*.mp4")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = f.Close()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp)
		}
	}()
	if err := encode(tmp); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, time.Time{}, info.ModTime()); err != nil {
		return err
	}
	// The original goes first: until it is in the trash, it stays where it
	// is and the result is thrown away.
	if err := toTrash(j.src); err != nil {
		return err
	}
	if err := os.Rename(tmp, j.dest); err != nil {
		keep = true
		return fmt.Errorf("%w: the original is in the trash, the result is %s", err, tmp)
	}
	return nil
}

// human writes a size the way a file manager does: "310 MB", "1.2 GB".
func human(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k:
		return fmt.Sprintf("%.1f GB", float64(n)/(k*k*k))
	case n >= k*k:
		return fmt.Sprintf("%.0f MB", float64(n)/(k*k))
	case n >= k:
		return fmt.Sprintf("%.0f KB", float64(n)/k)
	}
	return fmt.Sprintf("%d B", n)
}
