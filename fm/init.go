// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/assanoff/cmd/fm/internal/library"
)

func initCommand() *command {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var sw switches
	sw.register(fs, "write fm.conf from scratch, discarding what was changed in it")
	return &command{
		name:  "init",
		usage: "init [-f] [-n] [-q] [dir]",
		short: "Write an fm.conf template into each show, to fill in by hand",
		flags: fs,
		run: func(_ context.Context, args []string) error {
			if len(args) > 1 {
				return usagef("init takes one directory at most")
			}
			root := "."
			if len(args) == 1 {
				root = args[0]
			}
			lib, err := library.Open(root, library.LoadConfig())
			if err != nil {
				return err
			}
			shows, err := lib.Shows()
			if err != nil {
				return err
			}
			if len(shows) == 0 {
				return fmt.Errorf("no shows in %s: a show is a directory of MP3 files", root)
			}
			var failed bool
			for _, s := range shows {
				if err := initShow(s, &sw); err != nil {
					sw.say("%s: %v", s.Name, err)
					failed = true
				}
			}
			if failed {
				return errors.New("some templates were not written")
			}
			return nil
		},
	}
}

// initShow gives a show its hand-edited fm.conf. One that exists is never
// touched without -f: it is the user's.
//
// Which episodes to transcribe used to be marked here too, in an fm.hear per
// show that fm hear read. ai hear --files-from reads one list for a whole
// library, radio/hear.list, which does the same with no command of fm's.
func initShow(s *library.Show, sw *switches) error {
	return writeNew(filepath.Join(s.Dir, library.ShowConfig), configTemplate(s), sw)
}

// writeNew writes a template unless the file is there already.
func writeNew(path string, data []byte, sw *switches) error {
	if _, err := os.Stat(path); err == nil && !sw.force {
		sw.say("%s: exists, left alone", path)
		return nil
	}
	return put(path, data, sw)
}

// put writes a file, or under -n only says it would.
func put(path string, data []byte, sw *switches) error {
	if sw.dry {
		sw.say("%s: would be written", path)
		return nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

// configTemplate is an fm.conf with every setting commented out at the value
// in use, so the file changes nothing until a line is uncommented.
func configTemplate(s *library.Show) []byte {
	st := s.Settings
	var b bytes.Buffer
	b.WriteString(`# Settings of this show for fm. Each line holds the value in use now:
# remove its # and change it. A value here outranks ~/.config/fm/config,
# and FM_<KEY> in the environment outranks both.

`)
	for _, kv := range [][2]string{
		{"TITLE", st.Title},
		{"AUTHOR", st.Author},
		{"EMAIL", st.Email},
		{"DESCRIPTION", st.Description},
		{"CATEGORY", st.Category},
		{"LINK", st.Link},
		{"EXPLICIT", st.Explicit},
		{"COPYRIGHT", st.Copyright},
	} {
		fmt.Fprintf(&b, "# %s=%s\n", kv[0], kv[1])
	}
	fmt.Fprintf(&b, `
# The language of the feed.
# LANGUAGE=%s

# The order of the episodes: newest (by the date of the file), oldest or name.
# ORDER=%s
`, st.Language, cmp.Or(st.Order, "newest"))
	return b.Bytes()
}
