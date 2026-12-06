// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// The files a directory operand contributes, by extension.
var (
	audioExts = []string{".mp3", ".m4a", ".aac", ".wav", ".flac", ".ogg", ".opus", ".wma"}
	videoExts = []string{
		".mp4", ".mkv", ".avi", ".mov", ".wmv", ".flv", ".webm", ".m4v",
		".mpg", ".mpeg",
	}
)

// input is a file to work on, and the directory of the operand that named
// it: a result written below -d keeps the place its source had below that.
type input struct {
	path, root string
}

// collect turns operands into the files to work on. A file is taken as
// named, whatever its extension. A directory gives the files directly in it
// with one of exts, or all below it with recursive; hidden files and
// directories are left out, which keeps a half-written .media-* temporary
// or a .seek index from being taken for input.
func collect(operands []string, exts []string, recursive bool) ([]input, error) {
	var out []input
	for _, op := range operands {
		info, err := os.Stat(op)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, input{path: op, root: filepath.Dir(op)})
			continue
		}
		err = filepath.WalkDir(op, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			hidden := path != op && strings.HasPrefix(d.Name(), ".")
			switch {
			case d.IsDir() && (hidden || path != op && !recursive):
				return filepath.SkipDir
			case d.IsDir() || hidden:
				return nil
			}
			if slices.Contains(exts, strings.ToLower(filepath.Ext(path))) {
				out = append(out, input{path: path, root: op})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// outFlags are where a batch writes: -o for its one result, -d for a
// directory to put the results below. With neither, each result goes beside
// its source.
type outFlags struct {
	output, dir string
}

func (o *outFlags) register(f *flags) {
	f.stringVar(&o.output, "o", "output", "file", "", "write the one result here")
	f.stringVar(&o.dir, "d", "output-dir", "dir", "",
		"write the results below dir, laid out as their sources are")
}

// check reports what cannot be honoured together.
func (o *outFlags) check(inputs []input, inPlace bool) error {
	switch {
	case o.output != "" && o.dir != "":
		return usagef("-o names one result and -d a directory for them: not both")
	case inPlace && (o.output != "" || o.dir != ""):
		return usagef("-i writes over the sources: not with -o or -d")
	case o.output != "" && len(inputs) != 1:
		return usagef("-o names one result, and there are %d inputs; -d takes many",
			len(inputs))
	}
	return nil
}

// dest is where the result of in goes, named name.
func (o *outFlags) dest(in input, name string) string {
	switch {
	case o.output != "":
		return o.output
	case o.dir != "":
		rel, err := filepath.Rel(in.root, filepath.Dir(in.path))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			rel = "."
		}
		return filepath.Join(o.dir, rel, name)
	}
	return filepath.Join(filepath.Dir(in.path), name)
}

// place writes dest by way of a temporary file beside it, which fill writes:
// dest appears whole or not at all, and an interrupted run leaves nothing
// that looks finished. The temporary keeps dest's extension, which is how
// ffmpeg knows what to write.
func place(dest string, fill func(tmp string) error) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".media-*"+filepath.Ext(dest))
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = f.Close()
	defer func() { _ = os.Remove(tmp) }()
	if err := fill(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// copyFile is fill for a result that is its source unchanged.
func copyFile(src string) func(tmp string) error {
	return func(tmp string) error {
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// job is one file of a batch: where it comes from and where it goes.
type job struct {
	src, dest string
}

// defaultJobs is how many files a batch works on at once: one ffmpeg per two
// threads of the machine. Taking the sound out of a video or cutting a file
// keeps one core busy and waits on the disk otherwise, so running a few side
// by side is most of what makes a folder of them fast.
func defaultJobs() int {
	return max(1, runtime.NumCPU()/2)
}

// batch runs do over jobs, n at a time. do says whether it wrote its job's
// result; the results written are printed on standard output in the order of
// the jobs, whatever order they finish in, so a script reads the list it
// asked for. A job that fails is reported and the rest go on.
func batch(jobs []job, n int, sw *switches, do func(job) (bool, error)) error {
	type outcome struct {
		wrote bool
		err   error
	}
	done := make([]chan outcome, len(jobs))
	for i := range done {
		done[i] = make(chan outcome, 1)
	}
	slots := make(chan struct{}, max(1, n))
	go func() {
		for i, j := range jobs {
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				wrote, err := do(j)
				done[i] <- outcome{wrote, err}
			}()
		}
	}()
	failed := 0
	for i, j := range jobs {
		r := <-done[i]
		switch {
		case r.err != nil:
			sw.warn("%s: %v", j.src, r.err)
			failed++
		case r.wrote:
			_, _ = fmt.Fprintln(stdout, j.dest)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%s of %d failed", count(failed, "file"), len(jobs))
	}
	return nil
}
