// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixture is a repository in a temporary directory whose remote is a bare
// repository in another. Git runs for real; the go command never does.
type fixture struct {
	t      *testing.T
	dir    string // the working tree
	remote string // the bare repository

	// gorelease answers for gorelease; without it a call fails the test.
	gorelease func(args []string, p program) error
	// packages is what go list prints.
	packages string

	stdout, stderr bytes.Buffer
}

// noChange is the report of gorelease on an API that is the same.
const noChange = "# summary\nInferred base version: v0.1.0\nSuggested version: v0.1.1\n"

// newFixture returns a repository with the files, committed and pushed. A
// .rel.yaml is added unless files has one.
func newFixture(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	// Nothing of the user's git configuration, nor of a git that runs the
	// tests from a hook.
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if _, ok := os.LookupEnv(name); ok {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.com")
	}

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		t:        t,
		dir:      filepath.Join(root, "shop"),
		remote:   filepath.Join(root, "remote.git"),
		packages: "shop example.com/shop\n",
	}
	for _, dir := range []string{f.dir, f.remote} {
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	f.git("init", "--quiet", "--bare", f.remote)
	f.git("init", "--quiet", "--initial-branch=master")
	f.git("remote", "add", "origin", f.remote)
	if _, ok := files[configFile]; !ok {
		f.write(configFile, "suggest: [commits]\nverify: ['true']\n")
	}
	for name, text := range files {
		f.write(name, text)
	}
	f.commit("feat: the first commit")
	f.push()
	return f
}

// newModule returns a repository of one Go module, example.com/shop, with
// the configuration.
func newModule(t *testing.T, cfg string) *fixture {
	t.Helper()
	return newFixture(t, map[string]string{
		"go.mod":   "module example.com/shop\n",
		configFile: cfg,
	})
}

func (f *fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), "git", args...)
	cmd.Dir = f.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(name, text string) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// commit commits everything in the tree, or nothing, under message.
func (f *fixture) commit(message string) {
	f.t.Helper()
	f.git("add", "--all")
	f.git("commit", "--quiet", "--allow-empty", "--cleanup=verbatim", "-m", message)
}

func (f *fixture) push() {
	f.t.Helper()
	f.git("push", "--quiet", "origin", "master")
}

// release tags HEAD here and on the remote, as an earlier release did.
func (f *fixture) release(tag string) {
	f.t.Helper()
	f.git("tag", "-a", "-m", tag, tag)
	f.git("push", "--quiet", "origin", "refs/tags/"+tag)
}

// remoteTags returns the tags of the remote.
func (f *fixture) remoteTags() []string {
	f.t.Helper()
	return strings.Fields(f.git("--git-dir", f.remote, "tag", "--list"))
}

func (f *fixture) localTags() []string {
	f.t.Helper()
	return strings.Fields(f.git("tag", "--list"))
}

// run stands in for runProgram.
func (f *fixture) run(ctx context.Context, p program) error {
	if p.args[0] != "go" {
		return runProgram(ctx, p)
	}
	if p.args[1] == "list" {
		_, err := p.stdout.Write([]byte(f.packages))
		return err
	}
	if f.gorelease == nil || !slices.Contains(p.args, goreleasePackage) {
		f.t.Errorf("unexpected run of %q", p.args)
		return errors.New("unexpected")
	}
	return f.gorelease(p.args[3:], p)
}

// report makes gorelease print text, and fail with err unless it is nil.
func (f *fixture) report(text string, err error) {
	f.gorelease = func(_ []string, p program) error {
		_, _ = p.stdout.Write([]byte(text))
		return err
	}
}

// rel runs rel in the working tree and returns its exit code.
func (f *fixture) rel(args ...string) int {
	f.t.Helper()
	f.stdout.Reset()
	f.stderr.Reset()
	args = append([]string{"-C", f.dir}, args...)
	return run(f.t.Context(), args, f.run, &f.stdout, &f.stderr)
}

// want runs rel and checks its exit code, that its standard output is stdout
// and that its standard error has each of the parts of stderr.
func (f *fixture) want(code int, stdout string, stderr []string, args ...string) {
	f.t.Helper()
	got := f.rel(args...)
	if got != code {
		f.t.Errorf("rel %q: exit code %d, want %d", args, got, code)
	}
	if f.stdout.String() != stdout {
		f.t.Errorf("rel %q: stdout %q, want %q", args, f.stdout.String(), stdout)
	}
	for _, part := range stderr {
		if !strings.Contains(f.stderr.String(), part) {
			f.t.Errorf("rel %q: stderr has no %q", args, part)
		}
	}
	if f.t.Failed() {
		f.t.Logf("stderr:\n%s", f.stderr.String())
	}
}

// wantTags checks that both repositories have exactly these tags.
func (f *fixture) wantTags(tags ...string) {
	f.t.Helper()
	slices.Sort(tags)
	if got := f.localTags(); !slices.Equal(got, tags) {
		f.t.Errorf("local tags %q, want %q", got, tags)
	}
	if got := f.remoteTags(); !slices.Equal(got, tags) {
		f.t.Errorf("remote tags %q, want %q", got, tags)
	}
}
