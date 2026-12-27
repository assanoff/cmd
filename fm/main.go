// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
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

// command is one subcommand with its own flag set, the way the go tool does
// it: fm -h lists the commands and fm serve -h that command's flags.
type command struct {
	name  string
	usage string
	short string
	flags *flag.FlagSet
	run   func(ctx context.Context, args []string) error
}

var commands []*command

func init() {
	commands = []*command{
		serveCommand(),
		genCommand(),
		initCommand(),
		addCommand(),
	}
}

// gone maps a command that is no more to what took its place, so that a
// script written against it is told what to change rather than shown the
// whole help.
var gone = map[string]string{
	"hear": `is "ai hear --files-from radio/hear.list" since fm 0.6; ` +
		`see https://github.com/assanoff/cmd/blob/master/docs/fm.md#transcripts`,
	"chapters": `is "media chapters" since fm 0.7 ` +
		`(go install github.com/assanoff/cmd/media@latest); see "media chapters -h"`,
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: fm <command> [options]

Makes, publishes and plays podcasts from plain directories of audio.

commands:
`)
	w := tabwriter.NewWriter(os.Stderr, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		_, _ = fmt.Fprintf(w, "  %s\t%s\n", c.name, c.short)
	}
	_ = w.Flush()
	fmt.Fprint(os.Stderr, `
Run "fm <command> -h" for a command's flags. The rest is in
https://github.com/assanoff/cmd/blob/master/docs/fm.md
`)
	os.Exit(exitUsage)
}

func main() {
	log.SetPrefix("fm: ")
	log.SetFlags(0)
	flag.Usage = usage
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
	}
	switch args[0] {
	case "version", "-version", "--version":
		printVersion()
		return
	case "help":
		usage()
	}

	if now, ok := gone[args[0]]; ok {
		log.Printf("%q %s", args[0], now)
		os.Exit(exitUsage)
	}
	cmd := lookup(args[0])
	if cmd == nil {
		fmt.Fprintf(os.Stderr, "fm: unknown command %q\n\n", args[0])
		usage()
	}
	cmd.flags.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: fm %s\n\n%s\n\noptions:\n", cmd.usage, cmd.short)
		cmd.flags.PrintDefaults()
		os.Exit(exitUsage)
	}
	if err := cmd.flags.Parse(args[1:]); err != nil {
		os.Exit(exitUsage)
	}
	rest, err := operands(cmd.flags, args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "fm %s: %v\n", cmd.name, err)
		cmd.flags.Usage()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cmd.run(ctx, rest); err != nil {
		log.Print(err)
		os.Exit(exitCode(err))
	}
}

// operands returns what follows the flags of args, which fs has parsed.
//
// The flag package stops at the first operand, as POSIX has it, and takes
// anything after it for another operand: "fm serve . -p 8080" would look for
// a second directory named -p. A flag after an operand is reported as the
// mistake it is instead. After "--" anything goes, for a name that starts
// with a dash.
func operands(fs *flag.FlagSet, args []string) ([]string, error) {
	rest := fs.Args()
	if n := len(args) - len(rest); n > 0 && args[n-1] == "--" {
		return rest, nil
	}
	for _, a := range rest {
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			return nil, usagef("%s comes after an operand; flags go first", a)
		}
	}
	return rest, nil
}

func lookup(name string) *command {
	for _, c := range commands {
		if c.name == name {
			return c
		}
	}
	return nil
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

// switches are the flags every command that writes has: -f to do the work
// again although its result is there, -n to say what would be done without
// doing it, each with one long name, and -q to report only errors.
type switches struct {
	force, dry, quiet bool
}

func (s *switches) register(fs *flag.FlagSet, force string) {
	fs.BoolVar(&s.force, "f", false, force)
	fs.BoolVar(&s.force, "force", false, "same as -f")
	fs.BoolVar(&s.dry, "n", false, "say what would be done, change nothing")
	fs.BoolVar(&s.dry, "dry-run", false, "same as -n")
	fs.BoolVar(&s.quiet, "q", false, "report nothing but errors")
}

// say reports progress on standard error; standard output carries only what
// a script would read, such as the paths written.
func (s *switches) say(format string, args ...any) {
	if !s.quiet {
		fmt.Fprintf(os.Stderr, "fm: "+format+"\n", args...)
	}
}

func printVersion() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		fmt.Println("fm (devel)")
		return
	}
	fmt.Printf("fm %s\n", bi.Main.Version)
	fmt.Printf("go %s\n", bi.GoVersion)
}
