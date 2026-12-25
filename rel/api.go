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

// goreleasePackage is the program that compares the public API of a module
// with that of its latest release. It has no releases of its own, so it is
// pinned to a commit: the same change gives the same version on every machine.
const goreleasePackage = "golang.org/x/exp/cmd/gorelease@v0.0.0-20261009195045-ca0d7ba23607"

var (
	// errIncompatible says that gorelease found changes that need a new
	// major version, which it does not suggest by itself.
	errIncompatible = errors.New("incompatible changes were detected")

	// errNotStarted says that gorelease did not get to run: there is no go
	// command, or it could not download or build gorelease.
	errNotStarted = errors.New("gorelease could not be started")
)

// gorelease runs gorelease on the module and returns its report. The report
// is there whether or not gorelease approves, which is what the error tells.
func (a *app) gorelease(ctx context.Context, args ...string) (string, error) {
	var out, errOut strings.Builder
	command := append([]string{"go", "run", goreleasePackage}, args...)
	err := a.run(ctx, program{
		dir:    a.mod.dir,
		stdout: &out,
		stderr: &errOut,
		args:   command,
	})
	if err == nil {
		return out.String(), nil
	}
	err = fmt.Errorf("%s (in %s): %w: %s", strings.Join(command, " "), a.mod.dir, err,
		strings.TrimSpace(errOut.String()))
	// An error of its own gorelease prefixes with its name; the others are
	// those of the go command.
	started := out.Len() > 0 || strings.Contains("\n"+errOut.String(), "\ngorelease: ")
	if !started && ctx.Err() == nil {
		err = fmt.Errorf("%w: %w", errNotStarted, err)
	}
	return out.String(), err
}

// hasPublicPackages reports whether the module has packages that others can
// import: neither programs nor internal.
func (a *app) hasPublicPackages(ctx context.Context) bool {
	var out, errOut strings.Builder
	err := a.run(ctx, program{
		dir:    a.mod.dir,
		stdout: &out,
		stderr: &errOut,
		args:   []string{"go", "list", "-e", "-f", "{{.Name}} {{.ImportPath}}", "./..."},
	})
	if err != nil {
		return true // gorelease will tell what is wrong with the module.
	}
	for line := range strings.Lines(out.String()) {
		name, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name != "main" && !slices.Contains(strings.Split(path, "/"), "internal") {
			return true
		}
	}
	return false
}

// apiStep returns the step from current that the changes of the public API
// call for. When there is no API to compare, or no gorelease to do it, it
// says so and compared is false.
func (a *app) apiStep(ctx context.Context, current version) (s step, compared bool, err error) {
	if a.mod.path == "" {
		a.progress("%s has no go.mod and so no API to compare: the commits decide", a.mod.display)
		return 0, false, nil
	}
	if a.mod.pathMajor() > max(current.major, 1) {
		return stepMajor, true, nil // The module path says so already.
	}
	public := a.hasPublicPackages(ctx)
	report, runErr := a.gorelease(ctx)
	suggested, err := parseSuggestion(report)
	switch {
	case errors.Is(err, errIncompatible):
		return current.breaking(), true, nil
	case ctx.Err() != nil:
		return 0, false, fmt.Errorf("compare the public API: %w", ctx.Err())
	case !public:
		a.progress("%s has no public packages, so no API to compare: the commits decide",
			a.mod.display)
		return 0, false, nil
	case errors.Is(runErr, errNotStarted):
		a.print("warning: " + fmt.Sprintf("the public API was not compared with %s, the commits decide: %v",
			current, runErr))
		return 0, false, nil
	case err != nil:
		a.print(report)
		if runErr != nil {
			err = fmt.Errorf("%w\n%w", err, runErr)
		}
		return 0, false, fmt.Errorf("compare the public API with %s: %w\n"+
			"to go by the commits alone, set suggest: [%s] in %s",
			current, err, sourceCommits, configFile)
	}
	s, ok := current.stepTo(suggested)
	if !ok {
		return 0, false, fmt.Errorf("compare the public API with %s: gorelease suggests %s, "+
			"which is not one step above: is the tag pushed, and known to the module proxy?",
			current, suggested)
	}
	return s, true, nil
}

// parseSuggestion returns the version a report of gorelease suggests. The
// error is errIncompatible, or says why there is no suggestion.
func parseSuggestion(report string) (version, error) {
	const (
		suggestion = "Suggested version: "
		refusal    = "Cannot suggest a release version.\n"
	)
	// Only the summary counts; the diff above it quotes the code.
	_, summary, _ := strings.Cut("\n"+report, "\n# summary\n")
	if _, reason, ok := strings.Cut(summary, refusal); ok {
		reason = strings.TrimSpace(reason)
		if strings.HasPrefix(reason, "Incompatible changes were detected") {
			return version{}, errIncompatible
		}
		return version{}, fmt.Errorf("gorelease cannot suggest a version: %s", reason)
	}
	for line := range strings.Lines(summary) {
		rest, ok := strings.CutPrefix(line, suggestion)
		if !ok {
			continue
		}
		// In a module of several "(with tag radio/v0.1.0)" follows.
		text, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
		if v, ok := parseVersion(text); ok {
			return v, nil
		}
		return version{}, fmt.Errorf("gorelease suggests %q, which is not vX.Y.Z", text)
	}
	return version{}, errors.New("gorelease suggested no version")
}

// approves reports whether a report of gorelease finds v valid. It may do so
// and fail all the same, over a go.sum that lacks a sum it would like to see.
func approves(report string, v version) bool {
	for line := range strings.Lines(report) {
		if strings.HasPrefix(line, v.String()+" ") &&
			strings.Contains(line, " is a valid semantic version for this release") {
			return true
		}
	}
	return false
}

// validatesAPI reports whether gorelease has a say in every release of the
// module, one chosen by hand included.
func (a *app) validatesAPI(ctx context.Context) bool {
	return a.mod.path != "" && slices.Contains(a.cfg.Suggest, sourceAPI) &&
		a.hasPublicPackages(ctx)
}
