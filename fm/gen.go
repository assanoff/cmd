// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/library"
)

func genCommand() *command {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	var (
		base   = fs.String("u", "", "base URL the feeds link to (default: this machine on the local network)")
		port   = fs.String("p", "", "port of that default address (default "+library.DefaultPort+")")
		prefix = fs.String("prefix", "", `path the feeds hang under (default "/radio")`)
		sw     switches
	)
	sw.register(fs, "write every file, also those already up to date")
	return &command{
		name:  "gen",
		usage: "gen [-u url] [-p port] [-prefix path] [-f] [-n] [-q] [dir]",
		short: "Write the feeds and chapters documents to disk, for hosting without fm",
		flags: fs,
		run: func(_ context.Context, args []string) error {
			if len(args) > 1 {
				return usagef("gen takes one directory at most")
			}
			root := "."
			if len(args) == 1 {
				root = args[0]
			}
			cfg := library.LoadConfig().
				With("PORT", *port).With("PREFIX", *prefix).With("BASE_URL", *base)
			lib, err := library.Open(root, cfg)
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
			l := feed.Links{Base: cfg.BaseURL(), GUIDBase: cfg.BaseURL(), Prefix: cfg.Prefix()}
			sw.say("links point at %s%s", l.Base, l.Prefix)
			var failed bool
			for _, s := range shows {
				if err := gen(s, l, &sw); err != nil {
					sw.say("%s: %v", s.Name, err)
					failed = true
				}
			}
			if failed {
				return errors.New("some feeds were not written")
			}
			return nil
		},
	}
}

// gen writes one show's feed and chapters documents. A file whose content
// would not change is left alone, so its date says when it last changed.
func gen(s *library.Show, l feed.Links, sw *switches) error {
	var written, same int
	put := func(name string, data []byte) error {
		path := filepath.Join(s.Dir, name)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) && !sw.force {
			same++
			return nil
		}
		written++
		fmt.Println(path)
		if sw.dry {
			return nil
		}
		return os.WriteFile(path, data, 0o644)
	}

	rss, err := feed.RSS(s, l)
	if err != nil {
		return err
	}
	if err := put("feed.xml", rss); err != nil {
		return err
	}
	for _, e := range s.Episodes {
		doc, err := feed.Chapters(s, e, l)
		if err != nil {
			return err
		}
		if err := put(e.Base+".chapters.json", doc); err != nil {
			return err
		}
	}
	verb := "written"
	if sw.dry {
		verb = "would be written"
	}
	sw.say("%s: %s, %s %s, %d up to date", s.Name, feed.Count(len(s.Episodes), "episode"),
		feed.Count(written, "file"), verb, same)
	return nil
}
