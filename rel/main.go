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
	"slices"
	"strings"
	"syscall"
)

const usageText = `usage: rel [flags] <command>

commands:
	version            print the latest released version
	changes            list the commits since the latest release
	next               print the version the changes call for
	check [vX.Y.Z]     run every check of a release, tag nothing
	auto               release the version next prints
	patch|minor|major  release the next step, chosen by hand
	release vX.Y.Z     release the version given
	init               write .rel.yaml: the defaults, with comments

A release is an annotated tag on a commit that passed the checks, pushed to
the remote; CI publishes from it.

flags:
	-C DIR          run as if started in DIR
	--module NAME   the module to work on, in a repository of several
	--dry-run       check, then print what would be done; tag and push nothing
	--force         allow a dirty working tree, or no changes
	--remote NAME   the remote to release to (default origin)
	--branch NAME   the branch releases are cut from (default: the remote's)

The checks, the configuration in .rel.yaml and examples are in
https://github.com/assanoff/cmd/blob/master/docs/rel.md
`

// The exit codes of rel.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// unreleased stands for the version of what has none.
const unreleased = "(unreleased)"

// options are the flags of rel.
type options struct {
	dir    string
	module string
	remote string
	branch string
	dryRun bool
	force  bool
}

// app is one run of rel on one module.
type app struct {
	opts   options
	repo   repo
	mod    module
	cfg    config
	run    runFunc
	stdout io.Writer
	stderr io.Writer
}

// usageError is a wrong call of rel rather than a failure of the run.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], runProgram, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is rel without the process around it; it returns the exit code.
func run(ctx context.Context, args []string, exec runFunc, stdout, stderr io.Writer) int {
	a := &app{run: exec, stdout: stdout, stderr: stderr}
	err := a.main(ctx, args)
	if errors.Is(err, flag.ErrHelp) {
		err = a.output(usageText)
	}
	if err == nil {
		return exitOK
	}
	a.print("rel: " + err.Error())
	if _, ok := errors.AsType[usageError](err); ok {
		a.print(`run "rel -h" for usage`)
		return exitUsage
	}
	return exitFailure
}

// main reads the command line and runs its command.
func (a *app) main(ctx context.Context, args []string) error {
	words, err := a.opts.parse(args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return usagef("no command given")
	}
	name, words := words[0], words[1:]
	if err := checkArgs(name, words); err != nil {
		return err
	}
	a.repo, err = openRepo(ctx, a.run, a.opts.dir)
	if err != nil {
		return err
	}
	found, err := findModules(a.repo.dir)
	if err != nil {
		return err
	}
	if name == "init" {
		return a.initConfig(found)
	}
	if name == "version" && a.opts.module == "" && found.many {
		return a.printVersions(ctx, found.nested)
	}
	a.mod, err = found.pick(a.opts.module)
	if err != nil {
		return err
	}
	switch name {
	case "version":
		return a.printVersion(ctx)
	case "changes":
		return a.printChanges(ctx)
	}
	a.cfg, err = loadConfig(a.repo.dir, a.mod)
	if err != nil {
		return err
	}
	var t target
	switch name {
	case "next":
		return a.printSuggestion(ctx)
	case "patch":
		t.step = new(stepPatch)
	case "minor":
		t.step = new(stepMinor)
	case "major":
		t.step = new(stepMajor)
	}
	if len(words) > 0 {
		t.given = words[0]
	}
	return a.release(ctx, t, name == "check")
}

// parse reads the flags in args, before and after the command, and returns
// the other words. A flag after the command must not be lost: --dry-run is
// as likely to be typed there.
func (o *options) parse(args []string) ([]string, error) {
	f := flag.NewFlagSet("rel", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.dir, "C", ".", "")
	f.StringVar(&o.module, "module", "", "")
	f.StringVar(&o.remote, "remote", "origin", "")
	f.StringVar(&o.branch, "branch", "", "")
	f.BoolVar(&o.dryRun, "dry-run", false, "")
	f.BoolVar(&o.force, "force", false, "")
	var words []string
	for {
		err := f.Parse(args)
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		if err != nil {
			return nil, usageError{err}
		}
		if f.NArg() == 0 {
			break
		}
		words = append(words, f.Arg(0))
		args = f.Args()[1:]
	}
	// The names go into the arguments of git, which would take one with a
	// dash in front for an option.
	if o.remote == "" || strings.HasPrefix(o.remote, "-") {
		return nil, usagef("--remote %q is not the name of a remote", o.remote)
	}
	if strings.HasPrefix(o.branch, "-") {
		return nil, usagef("--branch %q is not the name of a branch", o.branch)
	}
	return words, nil
}

// checkArgs checks the command name and the number of its arguments.
func checkArgs(name string, args []string) error {
	most := 0
	switch name {
	case "version", "changes", "next", "auto", "patch", "minor", "major",
		"init":
	case "check":
		most = 1
	case "release":
		most = 1
		if len(args) == 0 {
			return usagef("release needs a version: rel release vX.Y.Z (or: rel auto, rel patch)")
		}
	default:
		return usagef("unknown command %q", name)
	}
	if len(args) > most {
		return usagef("%s: unexpected argument %q", name, args[most])
	}
	// A mistyped version is said at once, before the repository is looked
	// at: the guards would name something else first.
	if len(args) == 1 {
		if _, ok := parseVersion(args[0]); !ok {
			return usagef("%s: the version must be vX.Y.Z "+
				"(no prerelease/build suffix): got %s", name, args[0])
		}
	}
	return nil
}

// printVersion prints the latest released version of the module.
func (a *app) printVersion(ctx context.Context) error {
	tags, err := a.repo.tags(ctx)
	if err != nil {
		return fmt.Errorf("list the tags: %w", err)
	}
	return a.output(latestName(a.mod, tags) + "\n")
}

// printVersions prints the latest released version of each module.
func (a *app) printVersions(ctx context.Context, ms []module) error {
	tags, err := a.repo.tags(ctx)
	if err != nil {
		return fmt.Errorf("list the tags: %w", err)
	}
	var b strings.Builder
	for _, m := range ms {
		_, _ = fmt.Fprintf(&b, "  %-10s %s\n", m.name, latestName(m, tags))
	}
	return a.output(b.String())
}

// latestName returns the latest version of m among tags, for printing.
func latestName(m module, tags []string) string {
	if v, ok := m.latest(tags); ok {
		return v.String()
	}
	return unreleased
}

// printChanges prints the commits since the latest release of the module.
func (a *app) printChanges(ctx context.Context) error {
	h, err := a.repo.readHistory(ctx, a.mod)
	if err != nil {
		return err
	}
	var b strings.Builder
	switch {
	case h.released && a.mod.name == "":
		_, _ = fmt.Fprintf(&b, ">> commits since %s:\n", h.latest)
	case h.released:
		_, _ = fmt.Fprintf(&b, ">> commits touching %s since %s:\n", a.mod.name, h.latest)
	case a.mod.name == "":
		b.WriteString(">> no release yet; all commits:\n")
	default:
		_, _ = fmt.Fprintf(&b, ">> %s has no release yet; all commits touching it:\n", a.mod.name)
	}
	for _, c := range h.commits {
		_, _ = fmt.Fprintln(&b, c.hash, c.subject)
	}
	return a.output(b.String())
}

// printSuggestion prints the version the changes call for, which is the
// latest when they call for none.
func (a *app) printSuggestion(ctx context.Context) error {
	h, err := a.repo.readHistory(ctx, a.mod)
	if err != nil {
		return err
	}
	if slices.Contains(a.cfg.Suggest, sourceAPI) {
		// gorelease reads the working copy, not the commit.
		if _, err := a.checkClean(ctx); err != nil {
			return err
		}
	}
	v, needed, err := a.suggest(ctx, h)
	if err != nil {
		return err
	}
	if needed {
		return a.output(v.String() + "\n")
	}
	if len(h.commits) == 0 {
		return a.output(v.String() + " (no changes)\n")
	}
	a.print(a.nothingToRelease(h))
	return a.output(v.String() + "\n")
}

// output writes a result to standard output.
func (a *app) output(s string) error {
	if _, err := io.WriteString(a.stdout, s); err != nil {
		return fmt.Errorf("print the result: %w", err)
	}
	return nil
}

// print writes text to standard error on lines of its own. When that fails
// there is nowhere left to say so.
func (a *app) print(text string) {
	if text = strings.TrimRight(text, "\n"); text != "" {
		_, _ = fmt.Fprintln(a.stderr, text)
	}
}

// progress says what rel is doing.
func (a *app) progress(format string, args ...any) {
	a.print(">> " + fmt.Sprintf(format, args...))
}
