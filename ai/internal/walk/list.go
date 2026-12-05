// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package walk

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// listed reads the --files-from list.
//
// One path per line, relative to the directory the list is in, so a list
// means the same thing whichever directory it is run from; a list read from
// standard input is relative to the current one. A # at the start of a line or
// after a blank begins a comment, which is how a list keeps the inputs it does
// not want this time: commented out, with a note beside them. A line may be a
// glob, and then it chooses among files the way a directory does, by --ext.
//
// What xargs would do with the same list it does worse: it splits names at
// spaces, and it runs the command, and so loads the model, once per handful
// of names.
func (r Request) listed() ([]source, error) {
	var (
		data []byte
		dir  string
		err  error
	)
	if r.FilesFrom == "-" {
		data, err = io.ReadAll(os.Stdin)
		dir = "."
	} else {
		data, err = os.ReadFile(r.FilesFrom)
		dir = filepath.Dir(r.FilesFrom)
	}
	if err != nil {
		return nil, err
	}

	name := r.FilesFrom
	if name == "-" {
		name = "standard input"
	}

	var srcs []source
	for n, line := range strings.Split(string(data), "\n") {
		entry := uncomment(line)
		if entry == "" {
			continue
		}
		got, err := r.entry(dir, filepath.FromSlash(entry))
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", name, n+1, err)
		}
		if len(got) == 0 && r.Report != nil {
			r.Report("%s:%d: %s matches nothing", name, n+1, entry)
		}
		srcs = append(srcs, got...)
	}
	return srcs, nil
}

// entry resolves one line of a list. A name that exists is taken as written
// even when it holds a glob character: "Live [1999].mp3" is a file, not a
// pattern that fails to match it.
func (r Request) entry(dir, entry string) ([]source, error) {
	path, rel := entry, entry
	if filepath.IsAbs(entry) {
		rel = filepath.Base(entry)
	} else {
		path = filepath.Join(dir, entry)
	}

	if _, err := os.Stat(path); err == nil || !strings.ContainsAny(entry, "*?[") {
		return r.expand(path, rel, true)
	}

	matches, err := filepath.Glob(path)
	if err != nil {
		return nil, err
	}
	accept := extSet(r.Exts)

	var srcs []source
	for _, m := range matches {
		fi, err := os.Stat(m)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() && !accept[extOf(m)] {
			continue
		}
		rel := filepath.Base(m)
		if !filepath.IsAbs(entry) {
			if rel, err = filepath.Rel(dir, m); err != nil {
				return nil, err
			}
		}
		got, err := r.expand(m, rel, true)
		if err != nil {
			return nil, err
		}
		srcs = append(srcs, got...)
	}
	return srcs, nil
}

// uncomment strips a comment and the blanks around what is left. Only a #
// that starts a word begins a comment, as in the shell, so "track#2.mp3" is
// still a name.
func uncomment(line string) string {
	for i := 0; i < len(line); i++ {
		if line[i] == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			line = line[:i]
			break
		}
	}
	return strings.TrimSpace(line)
}
