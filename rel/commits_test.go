// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import "testing"

func TestClassify(t *testing.T) {
	for _, tt := range []struct {
		subject, body string
		want          kind
	}{
		{"feat: a", "", kindFeature},
		{"FEAT(ui): a", "", kindFeature},
		{"fix: a", "", kindFix},
		{"fix(api)!: a", "", kindBreaking},
		{"feat!: a", "", kindBreaking},
		{"docs!: a", "", kindBreaking},
		{"feat(a)!: b (c): d", "", kindBreaking},
		{"refactor: a", "BREAKING CHANGE: b", kindBreaking},
		{"refactor: a", "text\n\nBREAKING-CHANGE: b\n", kindBreaking},
		{"refactor: a", "not a BREAKING CHANGE", kindOther},
		{"chore: a", "", kindQuiet},
		{"Docs(readme): a", "", kindQuiet},
		{"test: a", "", kindQuiet},
		{"ci: a", "", kindQuiet},
		{"STYLE: a", "", kindQuiet},
		{"docs: a", "Why it was needed.\nNote: prose", kindQuiet},
		{"chore: merge the branch", "feat: a\nfix: b", kindFeature},
		{"perf: a", "", kindOther},
		{"build(deps): a", "", kindOther},
		{"docs are better", "", kindOther},
		{"documentation: a", "", kindOther},
		{"feature: a", "", kindOther},
		{"feat(ui)a", "", kindOther},
		{"a plain subject", "", kindOther},
	} {
		if got := classify(tt.subject, tt.body); got != tt.want {
			t.Errorf("classify(%q, %q) = %d, want %d", tt.subject, tt.body, got, tt.want)
		}
	}
}

func TestTagMessage(t *testing.T) {
	got := tagMessage("shop v0.2.0", []commit{
		{subject: "docs: d", kind: kindQuiet},
		{subject: "fix: c", kind: kindFix},
		{subject: "feat!: b", kind: kindBreaking},
		{subject: "feat: a2", kind: kindFeature},
		{subject: "plain", kind: kindOther},
		{subject: "feat: a1", kind: kindFeature},
	})
	want := `shop v0.2.0

Breaking changes:
- feat!: b

Features:
- feat: a2
- feat: a1

Fixes:
- fix: c

Other changes:
- docs: d
- plain
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSuggestFromCommits(t *testing.T) {
	for _, tt := range []struct {
		name    string
		latest  string
		commits []string
		want    string
	}{
		{"fix", "v0.1.0", []string{"fix: a"}, "v0.1.1"},
		{"feature", "v0.1.3", []string{"fix: a", "feat(ui): b", "docs: c"}, "v0.2.0"},
		{"breaking below v1", "v0.1.0", []string{"feat!: a"}, "v0.2.0"},
		{"breaking", "v1.1.0", []string{"fix(api)!: a", "feat: b"}, "v2.0.0"},
		{"breaking footer", "v1.1.0", []string{"fix: a\n\nBREAKING CHANGE: b"}, "v2.0.0"},
		{"feature from v1", "v1.1.0", []string{"feat: a"}, "v1.2.0"},
		{"other type", "v0.1.0", []string{"docs: a", "refactor: b"}, "v0.1.1"},
		{"no type", "v0.1.0", []string{"words"}, "v0.1.1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.release(tt.latest)
			for _, message := range tt.commits {
				f.commit(message)
			}
			f.want(exitOK, tt.want+"\n", nil, "suggest")
		})
	}
}

func TestSuggestWithoutChanges(t *testing.T) {
	f := newFixture(t, nil)
	f.want(exitOK, "v0.1.0\n", nil, "suggest")
	f.release("v0.4.0")
	f.want(exitOK, "v0.4.0 (no changes)\n", nil, "suggest")
	f.want(exitFailure, "", []string{"nothing changed since the last release"}, "auto")
	f.want(exitFailure, "", []string{"nothing changed since the last release"}, "auto", "--force")
	f.wantTags("v0.4.0")
}

func TestQuietCommitsCallForNoRelease(t *testing.T) {
	f := newFixture(t, nil)
	f.release("v0.4.0")
	for _, subject := range []string{"docs: a", "CI: b", "chore(deps): c", "test: d", "style: e"} {
		f.commit(subject)
	}
	f.push()
	says := []string{"nothing to release", "rel patch"}
	f.want(exitOK, "v0.4.0\n", says, "suggest")
	f.want(exitFailure, "", says, "auto")
	f.want(exitFailure, "", says, "--force", "auto")
	f.want(exitFailure, "", says, "check")
	f.wantTags("v0.4.0")
	f.want(exitOK, "", []string{"released v0.4.1"}, "patch")
	f.wantTags("v0.4.0", "v0.4.1")
}
