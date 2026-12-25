// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseIntoRemote(t *testing.T) {
	f := newFixture(t, nil)
	f.want(exitOK, "", []string{
		">> first release (v0.1.0); no prior tag to compare against", ">> released v0.1.0",
	}, "auto")
	if got := f.git("--git-dir", f.remote, "tag", "-l", "--format=%(contents)", "v0.1.0"); got != "shop v0.1.0" {
		t.Errorf("message of the first release %q", got)
	}

	f.commit("fix: b")
	f.commit("feat: a")
	f.commit("#12 odd subject")
	f.push()
	// Settings that make a push take more along.
	f.git("config", "push.followTags", "true")
	f.git("tag", "-a", "-m", "private", "private")
	f.want(exitOK, "", []string{
		">> commits since the last tag suggest v0.2.0",
		">> v0.2.0 is exactly one step above v0.1.0", ">> released v0.2.0",
	}, "auto")

	if got := strings.Join(f.remoteTags(), " "); got != "v0.1.0 v0.2.0" {
		t.Errorf("remote tags %q", got)
	}
	if got := f.git("--git-dir", f.remote, "cat-file", "-t", "v0.2.0"); got != "tag" {
		t.Errorf("v0.2.0 is a %s, want an annotated tag", got)
	}
	if got, want := f.git("rev-parse", "v0.2.0^{commit}"), f.git("rev-parse", "HEAD"); got != want {
		t.Errorf("v0.2.0 is at %s, want HEAD %s", got, want)
	}
	want := "shop v0.2.0\n\nFeatures:\n- feat: a\n\nFixes:\n- fix: b\n\nOther changes:\n- #12 odd subject"
	if got := f.git("--git-dir", f.remote, "tag", "-l", "--format=%(contents)", "v0.2.0"); got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
}

func TestSteppingByHand(t *testing.T) {
	for _, tt := range []struct{ command, first, next string }{
		{"patch", "v0.0.1", "v0.3.5"},
		{"minor", "v0.1.0", "v0.4.0"},
		{"major", "v1.0.0", "v1.0.0"},
	} {
		t.Run(tt.command, func(t *testing.T) {
			f := newFixture(t, nil)
			f.want(exitOK, "", nil, tt.command)
			f.wantTags(tt.first)

			f = newFixture(t, nil)
			f.release("v0.3.4")
			f.commit("words")
			f.push()
			f.want(exitOK, "", nil, tt.command)
			f.wantTags("v0.3.4", tt.next)
		})
	}
}

// refusal is a guard that fails: the state of the repository it fails in and
// what it says.
type refusal struct {
	name   string
	files  map[string]string
	set    func(f *fixture)
	args   []string
	says   string
	forced bool // whether --force lets it through
}

func refusals() []refusal {
	return []refusal{
		{
			name: "dirty tree",
			set:  func(f *fixture) { f.write("new.txt", "a") },
			args: []string{"patch"}, says: "working tree is dirty", forced: true,
		},
		{
			name: "nothing changed",
			set:  func(f *fixture) { f.release("v0.1.0") },
			args: []string{"patch"}, says: "changed since v0.1.0", forced: true,
		},
		{
			name: "not pushed", set: func(f *fixture) { f.commit("fix: a") },
			args: []string{"patch"}, says: "push it first: git push origin master",
		},
		{
			name: "no such branch", args: []string{"--branch", "stable", "patch"},
			says: "no origin/stable to release from",
		},
		{
			name: "no such remote", args: []string{"--remote", "upstream", "patch"},
			says: "none is known here",
		},
		{
			name: "not a version", args: []string{"release", "1.0"},
			says: "the version must be vX.Y.Z",
		},
		{
			name: "prerelease", args: []string{"release", "v1.0.0-rc.1"},
			says: "no prerelease/build suffix",
		},
		{
			name: "more than one step",
			set: func(f *fixture) {
				f.release("v0.1.0")
				f.commit("fix: a")
				f.push()
			},
			args: []string{"release", "v0.3.0"},
			says: "allowed: v0.1.1 (patch) | v0.2.0 (minor) | v1.0.0 (major)",
		},
		{
			name: "tag on the remote only",
			set: func(f *fixture) {
				f.release("v0.1.0")
				f.git("tag", "-d", "v0.1.0")
			},
			args: []string{"release", "v0.1.0"}, says: "tag v0.1.0 already exists on origin",
		},
		{
			name: "remote out of reach",
			set: func(f *fixture) {
				if err := os.RemoveAll(f.remote); err != nil {
					f.t.Fatal(err)
				}
			},
			args: []string{"patch"}, says: "the remote cannot be reached",
		},
		{
			name:  "module path without the major version",
			files: map[string]string{"go.mod": "module example.com/shop // the shop\n"},
			args:  []string{"release", "v2.0.0"},
			says:  "edit go.mod to 'module example.com/shop/v2'",
		},
		{
			name:  "module path of another major version",
			files: map[string]string{"go.mod": "module example.com/shop/v2\n"},
			args:  []string{"release", "v3.0.0"},
			says:  "edit go.mod to 'module example.com/shop/v3'",
		},
		{
			name:  "verification fails",
			files: map[string]string{configFile: "verify: ['echo one; false', 'echo two']\n"},
			args:  []string{"patch"}, says: "verify v0.0.1: echo one; false: exit status 1",
		},
		{
			name:  "verification changes the tree",
			files: map[string]string{configFile: "verify: ['echo a >generated.txt']\n"},
			args:  []string{"patch"}, says: "the generated code is out of date",
		},
	}
}

func TestRefusals(t *testing.T) {
	for _, tt := range refusals() {
		for _, force := range []bool{false, true} {
			name := tt.name
			args := tt.args
			if force {
				name += " with --force"
				args = append([]string{"--force"}, args...)
			}
			t.Run(name, func(t *testing.T) {
				f := newFixture(t, tt.files)
				if tt.set != nil {
					tt.set(f)
				}
				before := len(f.localTags())
				if force && tt.forced {
					f.want(exitOK, "", []string{"--force, continuing", "released"}, args...)
					return
				}
				f.want(exitFailure, "", []string{"rel: ", tt.says}, args...)
				if got := len(f.localTags()); got != before {
					t.Errorf("%d tags after, %d before", got, before)
				}
			})
		}
	}
}

func TestVerificationStopsAtTheFirstFailure(t *testing.T) {
	f := newFixture(t, map[string]string{configFile: "verify: ['echo one; false', 'echo two']\n"})
	f.want(exitFailure, "", []string{"one\n"}, "patch")
	if strings.Contains(f.stderr.String(), "two\n") {
		t.Error("the command after the one that failed was run")
	}
}

func TestReleasedVersionIsRefused(t *testing.T) {
	// The prerelease does not count, so the latest version is v0.2.0.
	f := newFixture(t, nil)
	f.git("tag", "v1.0.0-rc.1")
	f.release("v0.2.0")
	f.commit("fix: a")
	f.push()
	f.want(exitFailure, "", []string{"must be exactly one step above v0.2.0"}, "release", "v0.2.0")
	f.want(exitOK, "", nil, "release", "v0.2.1")
}

func TestForceOnADirtyTree(t *testing.T) {
	f := newFixture(t, map[string]string{configFile: "verify: ['test -f new.txt']\n"})
	f.write("new.txt", "a")
	f.want(exitOK, "", []string{
		"the tag points at HEAD, not at the uncommitted changes",
		"the verification runs on the dirty tree",
	}, "--force", "patch")
	if files := f.git("ls-tree", "--name-only", "v0.0.1"); strings.Contains(files, "new.txt") {
		t.Errorf("the tag has the uncommitted file: %s", files)
	}
}

func TestSuffixOfTheModulePath(t *testing.T) {
	f := newFixture(t, map[string]string{"go.mod": "module example.com/shop/v2\n"})
	f.release("v1.4.0")
	f.commit("feat!: a")
	f.push()
	f.want(exitOK, "", []string{"module path example.com/shop/v2 carries the v2 suffix"}, "auto")
	if got := f.git("tag", "-l", "--format=%(contents:subject)", "v2.0.0"); got != "shop v2.0.0" {
		t.Errorf("message %q", got)
	}
}

func TestDryRun(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	f := newFixture(t, map[string]string{configFile: "verify: ['touch " + marker + "']\n"})
	f.release("v0.1.0")
	f.commit("feat: a")
	f.push()
	want := "would run: touch " + marker + `
would tag HEAD as v0.2.0:

    shop v0.2.0

    Features:
    - feat: a

would push it: git push origin v0.2.0
`
	// The flag works after the command too: lost there it would release.
	for _, args := range [][]string{{"--dry-run", "auto"}, {"auto", "--dry-run"}, {"release", "v0.2.0", "--dry-run"}} {
		f.want(exitOK, want, nil, args...)
	}
	f.wantTags("v0.1.0")
	if _, err := os.Stat(marker); err == nil {
		t.Error("the verification ran")
	}
	f.write("new.txt", "a")
	f.want(exitFailure, "", []string{"working tree is dirty"}, "--dry-run", "auto")
}

func TestCheck(t *testing.T) {
	f := newFixture(t, map[string]string{configFile: "verify: ['echo verified']\n"})
	f.want(exitOK, "", []string{"verified\n", ">> v0.1.0 can be released"}, "check")
	f.want(exitOK, "", []string{">> v3.0.0 can be released"}, "check", "v3.0.0")
	f.release("v0.1.0")
	f.commit("fix: a")
	f.push()
	f.want(exitFailure, "", []string{"exactly one step above"}, "check", "v0.5.0")
	f.wantTags("v0.1.0")
}

func TestFailedPushKeepsTheTag(t *testing.T) {
	f := newFixture(t, nil)
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o750); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // A hook has to be executable.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.want(exitFailure, "", []string{"push v0.0.1", "push it: git push origin v0.0.1"}, "patch")
	if got := strings.Join(f.localTags(), " "); got != "v0.0.1" {
		t.Errorf("local tags %q", got)
	}
}

// TestReleasedLines: the lines of released are printed after the push, with
// the version in both of its forms.
func TestReleasedLines(t *testing.T) {
	f := newFixture(t, map[string]string{configFile: "released:\n" +
		"  - image example/shop:{number}\n  - install shop@{version}\n"})
	f.want(exitOK, "", []string{
		">> released v0.1.0", "   image example/shop:0.1.0",
		"   install shop@v0.1.0",
	}, "auto")
}
