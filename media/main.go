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
	"runtime/debug"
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
// media -h lists the commands and media chapters -h that command's flags.
type command struct {
	name  string
	usage string // after "media <name> "
	short string
	flags *flags
	run   func(ctx context.Context, args []string) error
}

func commands() []*command {
	return []*command{
		fetchCommand(),
		audioCommand(),
		trimCommand(),
		coverCommand(),
		mixCommand(),
		chaptersCommand(),
		shrinkCommand(),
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
	top := flag.NewFlagSet("media", flag.ContinueOnError)
	top.SetOutput(io.Discard)
	dir := top.String("C", "", "")
	help := top.Bool("h", false, "")
	top.BoolVar(help, "help", false, "")
	version := top.Bool("version", false, "")

	cmds := commands()
	if err := top.Parse(args); err != nil {
		_, _ = fmt.Fprintf(stderr, "media: %v\n\n", err)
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
		_, _ = fmt.Fprintf(stderr, "media: unknown command %q\n\n", args[0])
		usage(stderr, cmds)
		return exitUsage
	}

	operands, err := cmd.flags.parse(args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
		cmd.help(stdout)
		return 0
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "media %s: %v\n", cmd.name, err)
		_, _ = fmt.Fprintf(stderr, "run \"media %s -h\" for the options\n", cmd.name)
		return exitUsage
	}

	// -C is git's: everything after it, operands included, reads as if the
	// command had been started there.
	if *dir != "" {
		if err := os.Chdir(*dir); err != nil {
			_, _ = fmt.Fprintf(stderr, "media: -C: %v\n", err)
			return exitUsage
		}
	}

	if err := cmd.run(ctx, operands); err != nil {
		_, _ = fmt.Fprintf(stderr, "media %s: %v\n", cmd.name, err)
		return exitCode(err)
	}
	return 0
}

func usage(w io.Writer, cmds []*command) {
	_, _ = fmt.Fprint(w, `usage: media [-C dir] <command> [options] [arguments]

Works on audio and video files with ffmpeg, and leaves each result beside
its source.

commands:
`)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range cmds {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\n", c.name, c.short)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprint(w, `
options:
  -C dir  run as if media had been started in dir

Run "media <command> -h" for a command's options. The rest is in
https://github.com/assanoff/cmd/blob/master/docs/media.md
`)
}

func (c *command) help(w io.Writer) {
	_, _ = fmt.Fprintf(w, "usage: media %s %s\n\n%s\n", c.name, c.usage, c.short)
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

// switches are the flags every command that writes has: -f to do the work
// again although its result is there, -n to say what would be done without
// doing it, and -q to report only errors.
type switches struct {
	force, dry, quiet bool
}

func (s *switches) register(f *flags, force string) {
	f.boolVar(&s.force, "f", "force", force)
	f.boolVar(&s.dry, "n", "dry-run", "say what would be done, change nothing")
	f.boolVar(&s.quiet, "q", "quiet", "report nothing but errors")
}

// say reports progress on standard error; standard output carries only what
// a script would read, the paths written.
func (s *switches) say(format string, args ...any) {
	if !s.quiet {
		_, _ = fmt.Fprintf(stderr, "media: "+format+"\n", args...)
	}
}

// warn reports a failure, which -q does not silence.
func (s *switches) warn(format string, args ...any) {
	_, _ = fmt.Fprintf(stderr, "media: "+format+"\n", args...)
}

// count names n things: "1 chapter", "3 chapters".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func printVersion() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		_, _ = fmt.Fprintln(stdout, "media (devel)")
		return
	}
	_, _ = fmt.Fprintf(stdout, "media %s\n", bi.Main.Version)
	_, _ = fmt.Fprintf(stdout, "go    %s\n", bi.GoVersion)
}
