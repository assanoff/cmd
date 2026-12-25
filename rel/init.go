// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// configMode is the mode of a configuration file that init writes.
const configMode = 0o644

// initConfig writes a configuration file to start from: every key with its
// default and a comment on what it is for, so the file changes nothing until
// it is edited. With several modules and none named the file is that of the
// root, which all of them share. A file that exists is left alone; --dry-run
// prints the text and writes nothing.
func (a *app) initConfig(found modules) error {
	// The root of several modules: Go, with a first line of its own each.
	m := module{dir: a.repo.dir, path: "go"}
	if a.opts.module != "" || !found.many {
		var err error
		if m, err = found.pick(a.opts.module); err != nil {
			return err
		}
	}
	dir := a.repo.dir
	if m.name != "" {
		dir = m.dir
	}
	text := configTemplate(m)
	if a.opts.dryRun {
		return a.output(text)
	}
	file := filepath.Join(dir, configFile)
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, configMode)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists: edit it, or remove it first\n"+
			"       (rel init --dry-run prints a fresh one)", file)
	}
	if err != nil {
		return fmt.Errorf("write the configuration: %w", err)
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return fmt.Errorf("write the configuration: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write the configuration: %w", err)
	}
	a.progress("wrote %s: the defaults, with the other choices in comments", file)
	return nil
}

// configTemplate returns the text of a configuration file for m: its
// defaults as they are, and what else can be set in comments.
func configTemplate(m module) string {
	var b strings.Builder
	b.WriteString(`# The settings of rel (github.com/assanoff/cmd/rel). Every key is optional and
# is written here with its default, so this file changes nothing until it is
# edited. Lines that start with "# " and a key are choices to uncomment.

# verify: the commands a commit must pass before it is tagged. sh runs them in
# this directory, in order, up to the first that fails. A tree that was clean
# must be clean after them, so a command that generates code checks that what
# is committed is current. "verify: []" runs none.
`)
	if m.path != "" {
		b.WriteString(`verify:
  - go vet ./...
  - go test -race ./...
#  - make lint
#  - make generate
`)
	} else {
		b.WriteString(`# verify:
#   - make test
#   - make lint
`)
	}
	b.WriteString(`
# suggest: what "rel next" and "rel auto" take the next version from.
#   api      the public API compared with the latest release (gorelease): an
#            incompatible change is major (minor below v1), a compatible
#            addition is minor, anything else is patch
#   commits  the types of the commits: feat is minor, a "!" after the type or
#            BREAKING CHANGE is major (minor below v1), anything else is patch;
#            chore, docs, test, ci and style alone call for no release
# With both, the larger step wins. A program with no public packages goes by
# its commits; a library that goes by its API alone takes [api].
`)
	if m.path != "" {
		b.WriteString("suggest: [api, commits]\n" +
			"# suggest: [commits]\n# suggest: [api]\n")
	} else {
		b.WriteString("suggest: [commits]\n")
	}
	b.WriteString(`
# message: the first line of the message of the tag; the changes since the
# latest release follow it, by group. {version} is v1.2.3, {number} is 1.2.3.
`)
	if m.display != "" {
		fmt.Fprintf(&b, "message: %q\n", m.display+" {version}")
	} else {
		b.WriteString("# The default is the name of the module and the version.\n")
	}
	b.WriteString("# message: \"Release {version}\"\n")
	b.WriteString(`
# released: lines printed once the tag is pushed: where to watch what it
# publishes, how to install the version. The default is none. {module} is the
# name of the module, for a file that several modules share.
# released:
#   - https://github.com/OWNER/REPO/actions
#   - image ghcr.io/OWNER/REPO:{number}
`)
	if m.path != "" && m.display != "" {
		fmt.Fprintf(&b, "#   - go install %s@{version}\n", m.path)
	}
	return b.String()
}
