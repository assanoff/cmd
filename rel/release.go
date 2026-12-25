// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// firstVersion is what suggest names before the first release.
var firstVersion = version{0, 1, 0}

// target says which version to release: a given one, a step above the latest,
// or neither, for the one the changes call for.
type target struct {
	given string
	step  *step
}

// release checks that the target can be released and, unless checkOnly is
// set, tags it and pushes the tag. The first check that fails ends it.
func (a *app) release(ctx context.Context, t target, checkOnly bool) error {
	dirty, err := a.checkClean(ctx)
	if err != nil {
		return err
	}
	h, err := a.repo.readHistory(ctx, a.mod)
	if err != nil {
		return err
	}
	if t.given == "" {
		v, err := a.pick(ctx, t, h)
		if err != nil {
			return err
		}
		t.given = v.String()
	}
	if err := a.checkPushed(ctx); err != nil {
		return err
	}
	v, err := a.checkVersion(ctx, h, t.given)
	if err != nil {
		return err
	}
	if err := a.checkChanges(h); err != nil {
		return err
	}
	if a.opts.dryRun {
		return a.printPlan(ctx, h, v, checkOnly)
	}
	if err := a.verify(ctx, v, dirty); err != nil {
		return err
	}
	if checkOnly {
		a.progress("%s can be released", a.mod.tag(v))
		return nil
	}
	return a.publish(ctx, h, v)
}

// pick returns the version a step above the latest or, without a step, the
// one the changes call for.
func (a *app) pick(ctx context.Context, t target, h history) (version, error) {
	if t.step != nil {
		// The zero version is what the first release steps from.
		return h.latest.next(*t.step), nil
	}
	v, needed, err := a.suggest(ctx, h)
	if err != nil {
		return version{}, err
	}
	if !needed {
		return version{}, errors.New(a.nothingToRelease(h))
	}
	switch {
	case !slices.Contains(a.cfg.Suggest, sourceAPI):
		a.progress("commits since the last tag suggest %s", v)
	case !slices.Contains(a.cfg.Suggest, sourceCommits):
		a.progress("gorelease suggests %s", v)
	default:
		a.progress("the API and the commits since the last tag suggest %s", v)
	}
	return v, nil
}

// suggest returns the version the changes in h call for, and whether they
// call for one at all; without need it is the latest. The API has the last
// word on compatibility and the commits can only raise the step.
func (a *app) suggest(ctx context.Context, h history) (v version, needed bool, err error) {
	if !h.released {
		if slices.Contains(a.cfg.Suggest, sourceAPI) {
			a.progress("no release yet, so no API to compare with")
		}
		return firstVersion, true, nil
	}
	s := stepPatch
	byCommits := slices.Contains(a.cfg.Suggest, sourceCommits)
	if byCommits && len(h.commits) == 0 {
		return h.latest, false, nil
	}
	if slices.Contains(a.cfg.Suggest, sourceAPI) {
		api, compared, err := a.apiStep(ctx, h.latest)
		if err != nil {
			return version{}, false, err
		}
		if compared {
			s = api
			// A patch is what gorelease says of an API that is the same.
			needed = api > stepPatch || !byCommits
		} else {
			byCommits = true
		}
	}
	if byCommits {
		commits, release := commitStep(h.latest, h.commits)
		s = max(s, commits)
		needed = needed || release
	}
	if !needed {
		return h.latest, false, nil
	}
	return h.latest.next(s), true, nil
}

// nothingToRelease says why the changes in h call for no release.
func (a *app) nothingToRelease(h history) string {
	if len(h.commits) == 0 {
		if a.mod.name == "" {
			return "nothing changed since the last release"
		}
		return "nothing" + a.mod.in() + " changed since its last release"
	}
	return fmt.Sprintf("only chore, docs, test, ci and style commits%s since %s — nothing to release\n"+
		"       (to release anyway: %s)", a.mod.in(), h.latest, a.mod.command("patch"))
}

// checkClean refuses a working tree with uncommitted changes, so that the tag
// points at exactly what was verified and not at a copy nobody else will ever
// see. With --force it only warns, and reports that the tree is dirty.
func (a *app) checkClean(ctx context.Context) (dirty bool, err error) {
	status, err := a.repo.status(ctx)
	if err != nil {
		return false, fmt.Errorf("check the working tree: %w", err)
	}
	if status == "" {
		return false, nil
	}
	if !a.opts.force {
		return true, fmt.Errorf("working tree is dirty — commit (or stash) changes before releasing\n"+
			"%s\n       (--force to release HEAD without them)", status)
	}
	a.print("warning: working tree is dirty (--force, continuing): the tag points at HEAD, " +
		"not at the uncommitted changes, and the verification runs on the dirty tree\n" + status)
	return true, nil
}

// checkPushed refuses to tag a commit that is not on the branch of the remote
// yet: the tag would publish a commit no branch has. It reads the
// remote-tracking branch as of the last fetch or push and fetches nothing.
func (a *app) checkPushed(ctx context.Context) error {
	remote, branch := a.opts.remote, a.opts.branch
	if branch == "" {
		var err error
		if branch, err = a.repo.defaultBranch(ctx, remote); err != nil {
			return err
		}
	}
	ref := "refs/remotes/" + remote + "/" + branch
	known, err := a.repo.hasRef(ctx, ref)
	if err != nil {
		return fmt.Errorf("check the branch %s/%s: %w", remote, branch, err)
	}
	if !known {
		return fmt.Errorf("no %s/%s to release from (--branch <branch> for another one)",
			remote, branch)
	}
	pushed, err := a.repo.ask(ctx, "merge-base", "--is-ancestor", "HEAD", ref)
	if err != nil {
		return fmt.Errorf("check that HEAD is on %s/%s: %w", remote, branch, err)
	}
	if pushed {
		return nil
	}
	head, err := a.repo.head(ctx)
	if err != nil {
		return fmt.Errorf("find HEAD: %w", err)
	}
	return fmt.Errorf("HEAD %s is not on %s/%s\n       push it first: git push %s %s",
		head, remote, branch, remote, branch)
}

// checkVersion reads the version given and refuses one that is not exactly
// one step above the latest, one whose tag exists, here or on the remote, and
// one the module path does not fit.
func (a *app) checkVersion(ctx context.Context, h history, given string) (version, error) {
	v, ok := parseVersion(given)
	if !ok {
		return version{}, fmt.Errorf("the version must be vX.Y.Z "+
			"(no prerelease/build suffix): got %s", given)
	}
	if h.released {
		latest := a.mod.tag(h.latest)
		if _, ok := h.latest.stepTo(v); !ok {
			return version{}, fmt.Errorf("%s must be exactly one step above %s\n"+
				"       allowed: %s (patch) | %s (minor) | %s (major)", v, latest,
				h.latest.next(stepPatch), h.latest.next(stepMinor), h.latest.next(stepMajor))
		}
		a.progress("%s is exactly one step above %s", v, latest)
	} else {
		of := ""
		if a.mod.name != "" {
			of = " of " + a.mod.name
		}
		a.progress("first release%s (%s); no prior tag to compare against", of, v)
	}
	tag := a.mod.tag(v)
	exists, err := a.repo.hasRef(ctx, "refs/tags/"+tag)
	if err != nil {
		return version{}, fmt.Errorf("check the tag %s: %w", tag, err)
	}
	if exists {
		return version{}, fmt.Errorf("tag %s already exists", tag)
	}
	if err := a.checkModulePath(v); err != nil {
		return version{}, err
	}
	exists, err = a.repo.hasRemoteTag(ctx, a.opts.remote, tag)
	if err != nil {
		return version{}, fmt.Errorf("check that tag %s is not on %s: "+
			"the remote cannot be reached: %w", tag, a.opts.remote, err)
	}
	if exists {
		return version{}, fmt.Errorf("tag %s already exists on %s\n"+
			"       fetch it first: git fetch --tags %s", tag, a.opts.remote, a.opts.remote)
	}
	return v, nil
}

// checkModulePath refuses a major version that the module path does not
// carry: from v2 on, go install needs it there.
func (a *app) checkModulePath(v version) error {
	if a.mod.path == "" || v.major < 2 {
		return nil
	}
	if a.mod.pathMajor() == v.major {
		a.progress("module path %s carries the v%d suffix", a.mod.path, v.major)
		return nil
	}
	return fmt.Errorf("v%d requires the module path to end in /v%d — %sgo.mod says %s\n"+
		"       edit go.mod to 'module %s/v%d', fix the imports, commit, then release",
		v.major, v.major, a.mod.tagPrefix(), a.mod.path,
		majorSuffix.ReplaceAllString(a.mod.path, ""), v.major)
}

// checkChanges refuses to spend a version on a tree that has not changed
// since the latest release, unless --force asks for it.
func (a *app) checkChanges(h history) error {
	if !h.released || len(h.commits) > 0 {
		return nil
	}
	if a.opts.force {
		a.progress("no changes%s since %s (--force, continuing)", a.mod.in(), h.latest)
		return nil
	}
	return fmt.Errorf("nothing%s changed since %s — nothing to release\n"+
		"       (--force to release anyway)", a.mod.in(), a.mod.tag(h.latest))
}

// verify runs the commands of the configuration and, with the api source, has
// gorelease validate the version. A clean tree must still be clean after: it
// is not when the code a command generates is out of date.
func (a *app) verify(ctx context.Context, v version, dirty bool) error {
	for _, command := range a.cfg.Verify {
		a.progress("verifying %s: %s", v, command)
		if err := a.stream(ctx, a.mod.dir, "", "sh", "-c", command); err != nil {
			return fmt.Errorf("verify %s: %s: %w", v, command, err)
		}
	}
	if a.validatesAPI(ctx) {
		a.progress("validating %s against the public API (gorelease)", v)
		report, err := a.gorelease(ctx, "-version="+v.String())
		a.print(report)
		switch {
		case err != nil && !approves(report, v):
			return fmt.Errorf("validate %s against the public API: %w", v, err)
		case err != nil:
			a.print("warning: gorelease finds the version valid, but see its diagnostics above")
		}
	}
	if dirty {
		return nil
	}
	status, err := a.repo.status(ctx)
	if err != nil {
		return fmt.Errorf("check the working tree after the verification: %w", err)
	}
	if status != "" {
		return fmt.Errorf("the verification changed the tree: "+
			"the generated code is out of date — commit it, then release\n%s", status)
	}
	return nil
}

// message returns the message of the tag of v.
func (a *app) message(h history, v version) string {
	if !h.released {
		return tagMessage(a.cfg.title(v), nil)
	}
	return tagMessage(a.cfg.title(v), h.commits)
}

// pushCommand returns the command for the user to push tag by hand.
func (a *app) pushCommand(tag string) string {
	return "git push " + a.opts.remote + " " + tag
}

// publish tags HEAD as v and pushes the tag.
func (a *app) publish(ctx context.Context, h history, v version) error {
	tag := a.mod.tag(v)
	a.progress("tagging %s", tag)
	// The cleanup mode keeps lines that start with a #.
	err := a.stream(ctx, a.repo.dir, a.message(h, v),
		"git", "tag", "-a", "--cleanup=whitespace", "-F", "-", tag)
	if err != nil {
		return fmt.Errorf("tag %s: %w", tag, err)
	}
	a.progress("pushing %s", tag)
	// The tag and nothing else, whatever the user's configuration adds.
	ref := "refs/tags/" + tag
	err = a.stream(ctx, a.repo.dir, "", "git", "push", "--no-follow-tags",
		"--recurse-submodules=no", a.opts.remote, ref+":"+ref)
	if err != nil {
		return fmt.Errorf("push %s: %w\n"+
			"       the tag exists here but may not be on %s; push it: %s",
			tag, err, a.opts.remote, a.pushCommand(tag))
	}
	a.progress("released %s; CI publishes from the tag", tag)
	for _, line := range a.cfg.Released {
		// The file of the root serves every module of a repository.
		line = strings.ReplaceAll(line, "{module}", a.mod.display)
		a.print("   " + expand(line, v))
	}
	return nil
}

// stream runs a program in dir with input, sending all it prints to standard
// error: standard output is for the results of rel.
func (a *app) stream(ctx context.Context, dir, input string, args ...string) error {
	return a.run(ctx, program{
		dir:    dir,
		stdin:  strings.NewReader(input),
		stdout: a.stderr,
		stderr: a.stderr,
		args:   args,
	})
}

// printPlan prints what a release of v would do.
func (a *app) printPlan(ctx context.Context, h history, v version, checkOnly bool) error {
	var b strings.Builder
	for _, command := range a.cfg.Verify {
		_, _ = fmt.Fprintf(&b, "would run: %s\n", command)
	}
	if a.validatesAPI(ctx) {
		_, _ = fmt.Fprintf(&b, "would run: go run %s -version=%s\n", goreleasePackage, v)
	}
	if !checkOnly {
		tag := a.mod.tag(v)
		_, _ = fmt.Fprintf(&b, "would tag HEAD as %s:\n\n", tag)
		for line := range strings.Lines(a.message(h, v)) {
			_, _ = fmt.Fprintln(&b, strings.TrimRight("    "+line, " \n"))
		}
		_, _ = fmt.Fprintf(&b, "\nwould push it: %s\n", a.pushCommand(tag))
	}
	return a.output(b.String())
}
