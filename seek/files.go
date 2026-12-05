// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"text/tabwriter"
)

func lsCommand() *command {
	f := newFlags("ls")
	var format string
	f.stringVar(&format, "", "format", "FMT", "text", "text or json")

	return &command{
		name:  "ls",
		usage: "[--format fmt]",
		short: "list the indexed files",
		flags: f,
		run: func(ctx context.Context, args []string) error {
			if len(args) > 0 {
				return usagef("ls takes no arguments")
			}
			if format != "text" && format != "json" {
				return usagef("--format %s: want text or json", format)
			}
			root, idx, err := openRoot()
			if err != nil {
				return err
			}
			defer func() { _ = idx.Close() }()

			ms, err := idx.List(ctx)
			if err != nil {
				return err
			}
			files := make([]file, 0, len(ms))
			for _, m := range ms {
				files = append(files, toFile(root, m))
			}
			if format == "json" {
				return json.NewEncoder(stdout).Encode(files)
			}
			return printFiles(files)
		},
	}
}

// printFiles prints a file per line, and marks the ones gone from disk.
func printFiles(files []file) error {
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, f := range files {
		gone := ""
		if f.Missing {
			gone = "  (gone)"
		}
		_, err := fmt.Fprintf(tw, "%s\t%d\t%s\t%s%s\n", f.Duration, f.Passages, f.Indexed[:10], f.Path, gone)
		if err != nil {
			return err
		}
	}
	return tw.Flush()
}

func rmCommand() *command {
	f := newFlags("rm")
	var missing, dry, quiet bool
	f.boolVar(&missing, "", "missing", "drop every file that is gone from disk")
	f.boolVar(&dry, "n", "dry-run", "say what would be dropped, change nothing")
	f.boolVar(&quiet, "q", "quiet", "report nothing but errors")

	return &command{
		name:  "rm",
		usage: "[-n] [-q] file ... | --missing",
		short: "drop files from the index; the files themselves are not touched",
		flags: f,
		run: func(ctx context.Context, args []string) error {
			if missing == (len(args) > 0) {
				return usagef("give the files to drop, or --missing")
			}
			root, idx, err := openRoot()
			if err != nil {
				return err
			}
			defer func() { _ = idx.Close() }()

			ms, err := idx.List(ctx)
			if err != nil {
				return err
			}
			indexed := map[string]bool{}
			var gone []string
			for _, m := range ms {
				indexed[m.Path] = true
				if toFile(root, m).Missing {
					gone = append(gone, m.Path)
				}
			}

			drop := gone
			if !missing {
				if drop, err = named(root, args, indexed); err != nil {
					return err
				}
			}
			for _, p := range drop {
				if dry {
					_, _ = fmt.Fprintf(stdout, "drop %s\n", p)
					continue
				}
				if _, err := idx.Remove(ctx, p); err != nil {
					return err
				}
				say(quiet, "dropped %s", p)
			}
			return nil
		},
	}
}

// named resolves the arguments of rm to indexed paths. An argument is a path
// from here, or the path ls printed; the two differ below the root. A file
// need not exist any more: dropping what was moved or deleted is what rm is
// for.
func named(root string, args []string, indexed map[string]bool) ([]string, error) {
	var out []string
	var unknown []string
	for _, a := range args {
		if p, err := rel(root, a); err == nil && indexed[p] {
			out = append(out, p)
			continue
		}
		if indexed[a] {
			out = append(out, a)
			continue
		}
		unknown = append(unknown, a)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("not in the index: %v", unknown)
	}
	if len(out) == 0 {
		return nil, errors.New("nothing to drop")
	}
	return out, nil
}
