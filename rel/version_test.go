// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import "testing"

func TestParseVersion(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want version
		ok   bool
	}{
		{"v0.0.1", version{0, 0, 1}, true},
		{"v1.20.300", version{1, 20, 300}, true},
		{"1.2.3", version{}, false},
		{"v1.2", version{}, false},
		{"v1.2.3-rc.1", version{}, false},
		{"v1.2.3+meta", version{}, false},
		{"v01.2.3", version{}, false},
		{"radio/v1.2.3", version{}, false},
		{"v99999999999999999999.0.0", version{}, false},
		{"", version{}, false},
	} {
		got, ok := parseVersion(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("parseVersion(%q) = %v, %t, want %v, %t", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestSteps(t *testing.T) {
	from := version{1, 2, 3}
	for s, want := range map[step]version{
		stepPatch: {1, 2, 4},
		stepMinor: {1, 3, 0},
		stepMajor: {2, 0, 0},
	} {
		if got := from.next(s); got != want {
			t.Errorf("%v.next(%d) = %v, want %v", from, s, got, want)
		}
		if got, ok := from.stepTo(want); !ok || got != s {
			t.Errorf("%v.stepTo(%v) = %d, %t, want %d", from, want, got, ok, s)
		}
	}
	for _, to := range []version{{1, 2, 3}, {1, 2, 2}, {1, 2, 5}, {1, 3, 1}, {1, 4, 0}, {3, 0, 0}} {
		if _, ok := from.stepTo(to); ok {
			t.Errorf("%v.stepTo(%v) is a step, want none", from, to)
		}
	}
}

func TestLatest(t *testing.T) {
	tags := []string{
		"v0.9.0", "v0.10.0", "v0.2.0", "v1.0.0-rc.1", "nightly",
		"radio/v0.1.0", "radio/v0.3.0", "radio-x/v5.0.0",
	}
	for _, tt := range []struct {
		module string
		want   string
	}{
		{"", "v0.10.0"},
		{"radio", "v0.3.0"},
		{"ai", unreleased},
	} {
		if got := latestName(module{name: tt.module}, tags); got != tt.want {
			t.Errorf("latest of %q: got %s, want %s", tt.module, got, tt.want)
		}
	}
}
