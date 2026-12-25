// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"errors"
	"strings"
	"testing"
)

// The reports of gorelease, as it prints them.
const (
	compatible = `# example.com/shop/cart
## compatible changes
Suggested version: added

# summary
Inferred base version: v1.1.1
Suggested version: v1.2.0
`
	incompatible = `# example.com/shop/cart
## incompatible changes
A2: removed

# summary
Inferred base version: v1.1.1
Cannot suggest a release version.
Incompatible changes were detected.
`
	broken = `# example.com/shop/cart
## errors in release version:
cart/cart.go:3:15: undefined: Missing

# summary
Inferred base version: v1.1.1
Cannot suggest a release version.
Errors were found.
`
)

var errExit = errors.New("exit status 1")

func TestParseSuggestion(t *testing.T) {
	for _, tt := range []struct {
		name, report string
		want         version
		wantErr      string
	}{
		{"compatible", compatible, version{1, 2, 0}, ""},
		{"no change", noChange, version{0, 1, 1}, ""},
		{
			"module in a directory",
			"# summary\nSuggested version: v0.3.0 (with tag radio/v0.3.0)\n",
			version{0, 3, 0},
			"",
		},
		{"incompatible", incompatible, version{}, errIncompatible.Error()},
		{"errors", broken, version{}, "Errors were found"},
		{"no summary", "# example.com/shop\n", version{}, "suggested no version"},
		{"nothing", "", version{}, "suggested no version"},
		{"prerelease", "# summary\nSuggested version: v1.0.0-rc.1\n", version{}, "not vX.Y.Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSuggestion(tt.report)
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			if tt.wantErr == "" && err != nil {
				t.Errorf("got error %v, want none", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("got error %v, want one with %q", err, tt.wantErr)
			}
		})
	}
}

func TestSuggestFromAPIAndCommits(t *testing.T) {
	const minor = "# summary\nSuggested version: v0.2.0\n"
	for _, tt := range []struct {
		name     string
		suggest  string // of the configuration; "" for the default
		latest   string
		commit   string
		packages string
		report   string
		err      error
		want     string
		stderr   string
	}{
		{name: "api above commits", latest: "v0.1.0", commit: "fix: a", report: minor, want: "v0.2.0"},
		{name: "api above quiet commits", latest: "v0.1.0", commit: "docs: a", report: minor, want: "v0.2.0"},
		{name: "commits above api", latest: "v0.1.0", commit: "feat: a", report: noChange, want: "v0.2.0"},
		{name: "both say patch", latest: "v0.1.0", commit: "fix: a", report: noChange, want: "v0.1.1"},
		{
			name: "nothing to release", latest: "v0.1.0", commit: "docs: a", report: noChange,
			want: "v0.1.0", stderr: "rel patch",
		},
		{
			name: "incompatible whatever the commits say", latest: "v1.1.1", commit: "docs: a",
			report: incompatible, err: errExit, want: "v2.0.0",
		},
		{
			name: "incompatible below v1", latest: "v0.1.0", commit: "fix: a",
			report: incompatible, err: errExit, want: "v0.2.0",
		},
		{
			name: "api alone", suggest: "[api]", latest: "v0.1.0", commit: "feat!: a",
			report: noChange, want: "v0.1.1",
		},
		{
			name: "api alone and a quiet commit", suggest: "[api]", latest: "v0.1.0",
			commit: "docs: a", report: noChange, want: "v0.1.1",
		},
		{
			name: "no public packages", latest: "v0.1.0", commit: "feat: a",
			packages: "main example.com/shop\ncart example.com/shop/internal/cart\n",
			report:   broken, err: errExit, want: "v0.2.0", stderr: "no public packages",
		},
		{
			name: "all public packages removed", latest: "v1.1.1", commit: "fix: a",
			packages: "main example.com/shop\n",
			report:   incompatible, err: errExit, want: "v2.0.0",
		},
		{
			name: "gorelease not started", latest: "v0.1.0", commit: "feat: a",
			err: errExit, want: "v0.2.0", stderr: "the commits decide",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := "verify: []\n"
			if tt.suggest != "" {
				cfg += "suggest: " + tt.suggest + "\n"
			}
			f := newModule(t, cfg)
			f.release(tt.latest)
			f.commit(tt.commit)
			if tt.packages != "" {
				f.packages = tt.packages
			}
			f.report(tt.report, tt.err)
			f.want(exitOK, tt.want+"\n", []string{tt.stderr}, "suggest")
		})
	}
}

func TestSuggestStopsWhenGoreleaseFails(t *testing.T) {
	f := newModule(t, "verify: []\n")
	f.release("v0.1.0")
	f.commit("feat: a")
	command := "go run " + goreleasePackage

	f.report(broken, errExit)
	f.want(exitFailure, "", []string{"undefined: Missing", "Errors were found", command}, "suggest")

	f.gorelease = func(_ []string, p program) error {
		_, _ = p.stderr.Write([]byte("go: downloading x\ngorelease: no such version\nexit status 1\n"))
		return errExit
	}
	f.want(exitFailure, "", []string{"no such version", command, "suggest: [commits]"}, "suggest")

	f.report("# summary\nSuggested version: v0.0.9\n", nil)
	f.want(exitFailure, "", []string{"not one step above"}, "suggest")
}

func TestSuggestFromAPINeedsACleanTree(t *testing.T) {
	f := newModule(t, "verify: []\n")
	f.release("v0.1.0")
	f.commit("feat: a")
	f.report(noChange, nil)
	f.write("new.go", "package shop\n")
	f.want(exitFailure, "", []string{"working tree is dirty"}, "suggest")
	f.want(exitOK, "v0.2.0\n", []string{"working tree is dirty"}, "suggest", "--force")
}

func TestReleaseIsValidatedByGorelease(t *testing.T) {
	f := newModule(t, "verify: []\nsuggest: [api]\n")
	f.release("v1.1.1")
	f.commit("feat: a")
	f.push()
	refuse := true
	f.gorelease = func(args []string, p program) error {
		if len(args) != 1 || args[0] != "-version=v1.1.2" {
			t.Errorf("gorelease got %q", args)
		}
		if refuse {
			_, _ = p.stdout.Write([]byte("There are compatible changes\n"))
			return errExit
		}
		return nil
	}
	f.want(exitFailure, "", []string{"There are compatible changes", "validate v1.1.2"}, "patch")
	f.wantTags("v1.1.1")

	validate := f.gorelease
	f.report("# diagnostics\ngo.sum: one or more sums are missing.\n\n"+
		"# summary\nv1.1.2 is a valid semantic version for this release.\n", errExit)
	f.want(exitOK, "", []string{"sums are missing", "v1.1.2 can be released"}, "check", "v1.1.2")
	f.gorelease = validate
	refuse = false
	f.want(exitOK, "", []string{"released v1.1.2"}, "patch")
	f.wantTags("v1.1.1", "v1.1.2")
}
