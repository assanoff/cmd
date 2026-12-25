// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// module is what a release is of: the whole repository, or one directory of
// it with a go.mod and versions of its own.
type module struct {
	name    string // the directory, or "" for the whole repository
	dir     string // the absolute path of the directory
	path    string // the module path in go.mod, or "" without one
	display string // what to call it in messages
}

// majorSuffix matches the /vN at the end of a module path.
var majorSuffix = regexp.MustCompile(`/v([2-9]|[1-9]\d+)$`)

// tagPrefix returns what the tags of m have before the version.
func (m module) tagPrefix() string {
	if m.name == "" {
		return ""
	}
	return m.name + "/"
}

// tag returns the tag of version v of m.
func (m module) tag(v version) string { return m.tagPrefix() + v.String() }

// pathMajor returns the N of a module path that ends in /vN, or 0.
func (m module) pathMajor() int {
	s := majorSuffix.FindStringSubmatch(m.path)
	if s == nil {
		return 0
	}
	n, err := strconv.Atoi(s[1])
	if err != nil {
		return 0
	}
	return n
}

// command returns the command line of rel that does args for m, for hints.
func (m module) command(args string) string {
	if m.name == "" {
		return "rel " + args
	}
	return "rel --module " + m.name + " " + args
}

// in returns " in NAME" for a module of several and "" for a whole
// repository, for messages that say where nothing changed.
func (m module) in() string {
	if m.name == "" {
		return ""
	}
	return " in " + m.name
}

// latest returns the highest release version among tags, and whether there is
// one.
func (m module) latest(tags []string) (version, bool) {
	var versions []version
	for _, tag := range tags {
		rest, ok := strings.CutPrefix(tag, m.tagPrefix())
		if !ok {
			continue
		}
		if v, ok := parseVersion(rest); ok {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return version{}, false
	}
	return slices.MaxFunc(versions, version.compare), true
}

// modules are the modules of a repository.
type modules struct {
	nested []module // those in directories of the root, sorted by name
	main   module   // the one to work on without --module
	many   bool     // whether there is no such one, as nested has several
}

// findModules returns the modules of the repository at root.
func findModules(root string) (modules, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return modules{}, fmt.Errorf("find the modules: %w", err)
	}
	var found modules
	for _, entry := range entries {
		name := entry.Name()
		dir := filepath.Join(root, name)
		modPath, err := readModulePath(dir)
		if err != nil {
			return modules{}, err
		}
		if modPath != "" && !strings.HasPrefix(name, ".") {
			found.nested = append(found.nested, module{name, dir, modPath, name})
		}
	}
	rootPath, err := readModulePath(root)
	if err != nil {
		return modules{}, err
	}
	switch {
	case rootPath != "":
		name := path.Base(majorSuffix.ReplaceAllString(rootPath, ""))
		found.main = module{"", root, rootPath, name}
	case len(found.nested) == 0:
		found.main = module{"", root, "", filepath.Base(root)}
	case len(found.nested) == 1:
		found.main = found.nested[0]
	default:
		found.many = true
	}
	return found, nil
}

// pick returns the module called name, or the main one without a name.
func (ms modules) pick(name string) (module, error) {
	names := make([]string, len(ms.nested))
	for i, m := range ms.nested {
		names[i] = m.name
	}
	all := strings.Join(names, " ")
	if name == "" {
		if ms.many {
			return module{}, usagef("this command needs --module <name>; one of: %s", all)
		}
		return ms.main, nil
	}
	if i := slices.Index(names, name); i >= 0 {
		return ms.nested[i], nil
	}
	if len(names) == 0 {
		return module{}, usagef("no such module: %s: the repository is released as a whole, "+
			"without --module", name)
	}
	return module{}, usagef("no such module: %s; one of: %s", name, all)
}

// readModulePath returns the module path in the go.mod of dir, or "" when
// there is no such file. It reads the one directive only, which spares a
// dependency on a parser of the whole.
func readModulePath(dir string) (string, error) {
	file := filepath.Join(dir, "go.mod")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", nil //nolint:nilerr // A broken link in the root is no module.
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the module path: %w", err)
	}
	for line := range strings.Lines(string(data)) {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return strings.Trim(fields[1], "\"`"), nil
		}
	}
	return "", fmt.Errorf("read the module path: %s has no module directive", file)
}

// history is what happened to a module up to now.
type history struct {
	latest   version // of the highest release tag
	released bool    // whether there is one
	commits  []commit
}

// readHistory returns the latest release of m and the commits since it, or
// all the commits before the first release.
func (r repo) readHistory(ctx context.Context, m module) (history, error) {
	tags, err := r.tags(ctx)
	if err != nil {
		return history{}, fmt.Errorf("list the tags: %w", err)
	}
	var h history
	h.latest, h.released = m.latest(tags)
	since := ""
	if h.released {
		since = m.tag(h.latest)
	}
	h.commits, err = r.commits(ctx, since, m.name)
	if err != nil {
		return history{}, fmt.Errorf("list the commits of %s: %w", m.display, err)
	}
	return h, nil
}
