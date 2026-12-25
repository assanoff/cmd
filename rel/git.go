// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// program is one run of an external program.
type program struct {
	dir    string
	stdin  io.Reader // nil for none
	stdout io.Writer
	stderr io.Writer
	args   []string // the name of the program first
}

// runFunc runs a program to its end. Everything rel does outside its own
// process goes through one, so that tests can watch it and stand in for it.
type runFunc func(ctx context.Context, p program) error

// runProgram is the runFunc that runs programs for real.
func runProgram(ctx context.Context, p program) error {
	cmd := exec.CommandContext(ctx, p.args[0], p.args[1:]...)
	cmd.Dir = p.dir
	cmd.Stdin = p.stdin
	cmd.Stdout = p.stdout
	cmd.Stderr = p.stderr
	return cmd.Run()
}

// repo is a git repository.
type repo struct {
	dir string // the root of the working tree
	run runFunc
}

// openRepo returns the repository that dir is in.
func openRepo(ctx context.Context, run runFunc, dir string) (repo, error) {
	root, err := repo{dir, run}.git(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return repo{}, fmt.Errorf("find the repository of %s: %w", dir, err)
	}
	return repo{root, run}, nil
}

// git runs git in r and returns its output without the newline at the end.
// The error carries what git wrote to its standard error.
func (r repo) git(ctx context.Context, args ...string) (string, error) {
	var out, errOut strings.Builder
	err := r.run(ctx, program{
		dir:    r.dir,
		stdout: &out,
		stderr: &errOut,
		args:   append([]string{"git"}, args...),
	})
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err,
			strings.TrimSpace(errOut.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// ask runs a git command that answers a question with its exit status: 0 for
// yes, 1 for no.
func (r repo) ask(ctx context.Context, args ...string) (bool, error) {
	_, err := r.git(ctx, args...)
	if err == nil {
		return true, nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// status lists the uncommitted changes, untracked files included; it is empty
// for a clean tree.
func (r repo) status(ctx context.Context) (string, error) {
	return r.git(ctx, "status", "--porcelain", "--untracked-files=normal")
}

// head returns the abbreviated hash of the commit checked out.
func (r repo) head(ctx context.Context) (string, error) {
	return r.git(ctx, "rev-parse", "--short", "HEAD")
}

// hasRef reports whether the full ref name exists.
func (r repo) hasRef(ctx context.Context, name string) (bool, error) {
	return r.ask(ctx, "rev-parse", "--quiet", "--verify", name)
}

// defaultBranch returns the default branch of remote as known here.
func (r repo) defaultBranch(ctx context.Context, remote string) (string, error) {
	prefix := "refs/remotes/" + remote + "/"
	head := prefix + "HEAD"
	known, err := r.ask(ctx, "symbolic-ref", "--quiet", head)
	if err != nil {
		return "", err
	}
	if known {
		ref, err := r.git(ctx, "symbolic-ref", head)
		return strings.TrimPrefix(ref, prefix), err
	}
	for _, name := range []string{"master", "main"} {
		ok, err := r.hasRef(ctx, prefix+name)
		if err != nil {
			return "", err
		}
		if ok {
			return name, nil
		}
	}
	return "", fmt.Errorf("find the default branch of %s: none is known here\n"+
		"fetch it (git fetch %s) or name one with --branch", remote, remote)
}

// tags lists the tags of the repository.
func (r repo) tags(ctx context.Context) ([]string, error) {
	out, err := r.git(ctx, "for-each-ref", "--format=%(refname:strip=2)", "refs/tags/")
	return strings.Fields(out), err
}

// hasRemoteTag asks remote whether it has the tag.
func (r repo) hasRemoteTag(ctx context.Context, remote, tag string) (bool, error) {
	ref := "refs/tags/" + tag
	out, err := r.git(ctx, "ls-remote", "--tags", remote, ref)
	return strings.Contains(out, "\t"+ref), err
}
