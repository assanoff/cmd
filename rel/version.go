// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
)

// version is a release version, vX.Y.Z.
type version struct{ major, minor, patch int }

// step is the part of a version that a release increments. Larger steps
// compare greater.
type step int

const (
	stepPatch step = iota
	stepMinor
	stepMajor
)

// versionPattern matches vX.Y.Z without a prerelease or a build suffix.
var versionPattern = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)

// parseVersion reads a version of the form vX.Y.Z and reports whether s is
// one.
func parseVersion(s string) (version, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	var parts [3]int
	for i := range parts {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		parts[i] = n
	}
	return version{parts[0], parts[1], parts[2]}, true
}

func (v version) String() string {
	return fmt.Sprintf("v%d.%d.%d", v.major, v.minor, v.patch)
}

// compare orders versions by precedence, as [cmp.Compare] does.
func (v version) compare(w version) int {
	return cmp.Or(
		cmp.Compare(v.major, w.major),
		cmp.Compare(v.minor, w.minor),
		cmp.Compare(v.patch, w.patch),
	)
}

// next returns the version one step above v.
func (v version) next(s step) version {
	switch s {
	case stepMajor:
		return version{v.major + 1, 0, 0}
	case stepMinor:
		return version{v.major, v.minor + 1, 0}
	default:
		return version{v.major, v.minor, v.patch + 1}
	}
}

// breaking returns the step of a breaking change: semver reserves v0 for an
// API that is not stable yet, so there it is a minor one.
func (v version) breaking() step {
	if v.major == 0 {
		return stepMinor
	}
	return stepMajor
}

// stepTo returns the step that leads from v to w, and whether one does.
func (v version) stepTo(w version) (step, bool) {
	for _, s := range []step{stepPatch, stepMinor, stepMajor} {
		if v.next(s) == w {
			return s, true
		}
	}
	return 0, false
}
