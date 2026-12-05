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
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/library"
)

func initCommand() *command {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var sw switches
	sw.register(fs, "write both files from scratch, discarding what was changed in them")
	return &command{
		name:  "init",
		usage: "init [-f] [-n] [-q] [dir]",
		short: "Write fm.conf and fm.hear templates into each show, to fill in by hand",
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

// initShow gives a show its two hand-edited files. An fm.conf that exists is
// never touched without -f: it is the user's. An fm.hear that exists only
// grows, by the episodes it does not mention yet, so its marks survive.
func initShow(s *library.Show, sw *switches) error {
	conf := filepath.Join(s.Dir, library.ShowConfig)
	if err := writeNew(conf, configTemplate(s), sw); err != nil {
		return err
	}

	list := filepath.Join(s.Dir, library.HearList)
	old, err := os.ReadFile(list)
	if errors.Is(err, fs.ErrNotExist) || sw.force {
		return writeNew(list, hearTemplate(s), sw)
	}
	if err != nil {
		return err
	}
	missing := s.Unlisted(string(old))
	if len(missing) == 0 {
		sw.say("%s: lists every episode", list)
		return nil
	}
	if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
		old = append(old, '\n')
	}
	sw.say("%s: adding %s", list, feed.Count(len(missing), "new episode"))
	return put(list, append(old, hearLines(missing)...), sw)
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
# The language of the feed. Set here, it also tells fm hear what is spoken,
# which beats letting the recogniser guess from the first seconds.
# LANGUAGE=%s

# The order of the episodes: newest (by the date of the file), oldest or name.
# ORDER=%s
`, st.Language, cmp.Or(st.Order, "newest"))
	return b.Bytes()
}

// hearTemplate is an fm.hear listing every episode, each commented out, so
// it marks nothing until some are uncommented.
func hearTemplate(s *library.Show) []byte {
	var b bytes.Buffer
	b.WriteString(`# The episodes "fm hear" transcribes, each into <episode>.srt beside its
# audio: remove the # in front of those wanted. A line may also be a
# pattern: * for every episode, WCTR* for those whose names start so.
# An episode that has its .srt is skipped; fm hear -f does it again.
# fm init adds new episodes to this list and keeps what is marked.

`)
	b.Write(hearLines(s.Episodes))
	return b.Bytes()
}

// hearLines lists episodes, commented out, by name, each with its title and
// length to decide by: the length is what transcribing it costs.
func hearLines(eps []*library.Episode) []byte {
	eps = slices.Clone(eps)
	slices.SortFunc(eps, func(a, b *library.Episode) int {
		return cmp.Compare(a.Base, b.Base)
	})
	width := 0
	for _, e := range eps {
		width = max(width, len(e.Base))
	}
	var b bytes.Buffer
	for _, e := range eps {
		note := feed.Clock(e.Duration)
		if e.Title != e.Base {
			note = e.Title + ", " + note
		}
		fmt.Fprintf(&b, "# %-*s  # %s\n", width, e.Base, note)
	}
	return b.Bytes()
}
