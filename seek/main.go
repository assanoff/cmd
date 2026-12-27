// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"
)

// Exit codes. Scripts tell "called wrong" from "failed" by them, so they are
// part of the interface.
const (
	exitError = 1
	exitUsage = 2
)

// Where results and progress go. Variables rather than os.Stdout and
// os.Stderr written out at each use, so that a test can read them.
var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

// command is one subcommand with its own flags, the way the go tool does it:
// seek -h lists the commands and seek find -h that command's flags.
type command struct {
	name  string
	usage string // after "seek <name> "
	short string
	flags *flags
	run   func(ctx context.Context, args []string) error
}

func commands() []*command {
	return []*command{
		indexCommand(),
		findCommand(),
		lsCommand(),
		rmCommand(),
		serveCommand(),
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

// run is the whole program but for the process around it.
func run(ctx context.Context, args []string) int {
	top := flag.NewFlagSet("seek", flag.ContinueOnError)
	top.SetOutput(io.Discard)
	dir := top.String("C", "", "")
	help := top.Bool("h", false, "")
	top.BoolVar(help, "help", false, "")
	version := top.Bool("version", false, "")

	cmds := commands()
	if err := top.Parse(args); err != nil {
		_, _ = fmt.Fprintf(stderr, "seek: %v\n\n", err)
		usage(stderr, cmds)
		return exitUsage
	}
	args = top.Args()

	switch {
	case *version || len(args) > 0 && args[0] == "version":
		printVersion()
		return 0
	case *help || len(args) > 0 && args[0] == "help":
		usage(stdout, cmds)
		return 0
	case len(args) == 0:
		usage(stderr, cmds)
		return exitUsage
	}

	var cmd *command
	for _, c := range cmds {
		if c.name == args[0] {
			cmd = c
		}
	}
	if cmd == nil {
		_, _ = fmt.Fprintf(stderr, "seek: unknown command %q\n\n", args[0])
		usage(stderr, cmds)
		return exitUsage
	}

	operands, err := cmd.flags.parse(args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
		cmd.help(stdout)
		return 0
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "seek %s: %v\n", cmd.name, err)
		_, _ = fmt.Fprintf(stderr, "run \"seek %s -h\" for the options\n", cmd.name)
		return exitUsage
	}

	// -C is git's: everything after it, operands included, reads as if the
	// command had been started there.
	if *dir != "" {
		if err := os.Chdir(*dir); err != nil {
			_, _ = fmt.Fprintf(stderr, "seek: -C: %v\n", err)
			return exitUsage
		}
	}

	if err := cmd.run(ctx, operands); err != nil {
		_, _ = fmt.Fprintf(stderr, "seek %s: %v\n", cmd.name, err)
		return exitCode(err)
	}
	return 0
}

func usage(w io.Writer, cmds []*command) {
	_, _ = fmt.Fprint(w, `usage: seek [-C dir] <command> [options] [arguments]

Finds where something was said in audio and video, by meaning and by words,
from the transcripts beside the files.

commands:
`)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range cmds {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\n", c.name, c.short)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprint(w, `
options:
  -C dir  run as if seek had been started in dir

Run "seek <command> -h" for a command's options. The rest is in
https://github.com/assanoff/cmd/blob/master/docs/seek.md
`)
}

func (c *command) help(w io.Writer) {
	_, _ = fmt.Fprintf(w, "usage: seek %s %s\n\n%s\n", c.name, c.usage, c.short)
	if c.flags.any() {
		_, _ = fmt.Fprint(w, "\noptions:\n")
		c.flags.print(w)
	}
}

// usageError is a caller's mistake rather than a failure.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

func exitCode(err error) int {
	if errors.As(err, new(usageError)) {
		return exitUsage
	}
	return exitError
}

// say reports progress on standard error; standard output carries only what a
// script would read.
func say(quiet bool, format string, args ...any) {
	if !quiet {
		_, _ = fmt.Fprintf(stderr, "seek: "+format+"\n", args...)
	}
}

func printVersion() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		_, _ = fmt.Fprintln(stdout, "seek (devel)")
		return
	}
	_, _ = fmt.Fprintf(stdout, "seek %s\n", bi.Main.Version)
	_, _ = fmt.Fprintf(stdout, "go   %s\n", bi.GoVersion)
}

// The index lives in .seek at the root of the tree it covers, so the tree
// carries it along when it is moved or copied, and every path in it is
// relative to that root.
const (
	dotSeek   = ".seek"
	indexFile = "index.db"
)

// findRoot returns the nearest directory, dir or one above it, that holds an
// index — the way git finds .git.
func findRoot(dir string) (string, bool) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		if fi, err := os.Stat(filepath.Join(dir, dotSeek, indexFile)); err == nil && !fi.IsDir() {
			return dir, true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// indexPath is the index file of the tree at root.
func indexPath(root string) string {
	return filepath.Join(root, dotSeek, indexFile)
}

// errNoIndex is what every command but index says outside an indexed tree.
var errNoIndex = errors.New(`no index here or above; "seek index" makes one`)

// rel turns a path into the form the index keeps: relative to root, with
// forward slashes. A path outside the root is the caller's mistake.
func rel(root, path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(root, abs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", usagef("%s is outside the index at %s", path, root)
	}
	return filepath.ToSlash(r), nil
}

// abs turns a path the index keeps back into one on disk.
func abs(root, rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}
