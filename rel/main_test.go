// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// newModules returns a repository of two modules: radio, released as v0.2.0
// and changed since, and ai, never released.
func newModules(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, map[string]string{
		"radio/go.mod": "module example.com/cmd/radio\n",
		"ai/go.mod":    "module example.com/cmd/ai\n",
	})
	f.release("radio/v0.2.0")
	f.write("ai/main.go", "package main\n")
	f.commit("feat(ai)!: a")
	f.write("radio/main.go", "package main\n")
	f.commit("fix(radio): b")
	f.push()
	return f
}

func TestSeveralModules(t *testing.T) {
	f := newModules(t)
	f.want(exitOK, "  ai         (unreleased)\n  radio      v0.2.0\n", nil, "version")
	f.want(exitOK, "v0.2.0\n", nil, "--module", "radio", "version")
	f.want(exitOK, "(unreleased)\n", nil, "--module", "ai", "version")
	f.want(exitOK, "v0.2.1\n", nil, "--module", "radio", "next")
	for _, command := range []string{"changes", "next", "auto", "patch", "check"} {
		f.want(exitUsage, "", []string{"this command needs --module <name>; one of: ai radio"}, command)
	}
	f.want(exitUsage, "", []string{"no such module: tv; one of: ai radio"}, "--module", "tv", "patch")

	f.write(configFile, "suggest: [commits]\nverify: ['true']\n"+
		"released: ['install example.com/{module}@{version}']\n")
	f.commit("chore: the hints of a release")
	f.push()
	f.want(exitOK, "", []string{
		">> released radio/v0.2.1",
		"   install example.com/radio@v0.2.1",
	}, "--module", "radio", "auto")
	f.want(exitOK, "", []string{">> first release of ai (v0.1.0)"}, "--module", "ai", "auto")
	f.wantTags("ai/v0.1.0", "radio/v0.2.0", "radio/v0.2.1")
	want := "radio v0.2.1\n\nFixes:\n- fix(radio): b"
	if got := f.git("tag", "-l", "--format=%(contents)", "radio/v0.2.1"); got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	f.want(exitOK, "v0.2.1 (no changes)\n", nil, "--module", "radio", "next")
	f.want(exitFailure, "", []string{"nothing in radio changed since radio/v0.2.1"},
		"--module", "radio", "patch")
}

func TestVerificationRunsInTheModule(t *testing.T) {
	f := newModules(t)
	// The name of the directory and not its path: the sh of Windows prints
	// a path of its own form, /tmp/... for C:\Users\...\Temp.
	f.write(configFile, "suggest: [commits]\nverify: ['basename \"$PWD\"']\n")
	f.commit("chore: configure rel")
	f.push()
	f.want(exitOK, "", []string{"\nradio\n"}, "--module", "radio", "check")
}

func TestChanges(t *testing.T) {
	f := newModules(t)
	f.rel("--module", "radio", "changes")
	lines := strings.Split(f.stdout.String(), "\n")
	if len(lines) != 3 || lines[0] != ">> commits touching radio since v0.2.0:" ||
		!strings.HasSuffix(lines[1], " fix(radio): b") {
		t.Errorf("got %q", lines)
	}
	f.rel("--module", "ai", "changes")
	if got := f.stdout.String(); !strings.HasPrefix(got, ">> ai has no release yet; all commits touching it:\n") ||
		strings.Count(got, "\n") != 3 {
		t.Errorf("got %q", got)
	}

	f = newFixture(t, nil)
	f.want(exitOK, ">> no release yet; all commits:\n"+f.git("log", "--oneline")+"\n", nil, "changes")
	f.release("v0.1.0")
	f.want(exitOK, ">> commits since v0.1.0:\n", nil, "changes")
}

func TestOneNestedModule(t *testing.T) {
	f := newFixture(t, map[string]string{"radio/go.mod": "module example.com/cmd/radio\n"})
	f.want(exitOK, "", nil, "patch")
	f.wantTags("radio/v0.0.1")
}

func TestModuleBesideTheRoot(t *testing.T) {
	f := newFixture(t, map[string]string{
		"go.mod":       "module example.com/shop\n",
		"tools/go.mod": "module example.com/shop/tools\n",
	})
	f.want(exitOK, "", nil, "patch")
	f.want(exitOK, "", nil, "--module", "tools", "minor")
	f.wantTags("tools/v0.1.0", "v0.0.1")
}

func TestRunsFromADirectoryOfTheRepository(t *testing.T) {
	f := newFixture(t, map[string]string{"docs/a.md": "a"})
	f.release("v0.3.0")
	f.want(exitOK, "v0.3.0\n", nil, "-C", filepath.Join(f.dir, "docs"), "version")
}

func TestExitCodes(t *testing.T) {
	f := newFixture(t, nil)
	for _, tt := range []struct {
		name string
		args []string
		code int
		says string
	}{
		{"no command", nil, exitUsage, "no command given"},
		{"unknown command", []string{"publish"}, exitUsage, `unknown command "publish"`},
		{"unknown flag", []string{"--fast", "auto"}, exitUsage, "-fast"},
		{"release without a version", []string{"release"}, exitUsage, "rel release vX.Y.Z"},
		{"an argument too many", []string{"patch", "v0.1.0"}, exitUsage, `unexpected argument "v0.1.0"`},
		{"remote like an option", []string{"--remote=--exec=x", "patch"}, exitUsage, "--remote"},
		{"branch like an option", []string{"--branch=-x", "patch"}, exitUsage, "--branch"},
		{"module of a whole repository", []string{"--module", "radio", "patch"}, exitUsage, "no such module"},
		{"no repository", []string{"-C", t.TempDir(), "version"}, exitFailure, "find the repository"},
		{"not a version", []string{"release", "v1"}, exitUsage, "vX.Y.Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f.t = t
			f.want(tt.code, "", []string{tt.says}, tt.args...)
		})
	}
	f.t = t
	f.want(exitOK, usageText, nil, "-h")
	f.want(exitOK, "(unreleased)\n", nil, "version")
}

// TestVersionArgument: a version that is not vX.Y.Z is a usage error, said
// before any guard looks at the repository.
func TestVersionArgument(t *testing.T) {
	f := newFixture(t, nil)
	f.write("dirty.txt", "not committed")
	for _, v := range []string{
		"v1.2", "1.2.3", "v0.4.1-rc1", "v0.4.1+build",
		"v01.2.3", "vX.Y.Z",
	} {
		for _, command := range []string{"release", "check"} {
			f.want(exitUsage, "", []string{
				"the version must be vX.Y.Z",
				"got " + v,
			}, command, v)
		}
	}
	// A well-formed one goes on to the guards.
	f.want(exitFailure, "", []string{"working tree is dirty"}, "release",
		"v0.1.0")
}
