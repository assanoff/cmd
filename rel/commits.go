// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// commit is one commit of the history of a module.
type commit struct {
	hash    string // abbreviated
	subject string
	kind    kind
}

// kind is what a commit does to the users of a module. The more it asks of a
// version, the greater it is.
type kind int

const (
	kindQuiet kind = iota // of no concern to the users: no release for it
	kindOther
	kindFix
	kindFeature
	kindBreaking
)

// logFormat makes git log print the hash, the subject and the body of a
// commit, the first two on lines of their own.
const logFormat = "--format=%h%n%s%n%b"

// The patterns are those of git log piped into grep, one line at a time, so a
// type may have any scope and stand in the body as well.
var (
	breakingPattern = regexp.MustCompile(`^(?i:[a-z]+(\(.+\))?!:)|^BREAKING[ -]CHANGE`)
	featurePattern  = regexp.MustCompile(`^(?i:feat(\(.+\))?:)`)
	fixPattern      = regexp.MustCompile(`^(?i:fix(\(.+\))?:)`)
	quietPattern    = regexp.MustCompile(`^(?i:(chore|docs|test|ci|style)(\(.+\))?:)`)
)

// commits returns the commits after the tag since, or all of them when it is
// empty, newest first. With a dir only those that touch it count.
func (r repo) commits(ctx context.Context, since, dir string) ([]commit, error) {
	args := []string{"log", "-z", "--no-show-signature", logFormat}
	if since != "" {
		args = append(args, "refs/tags/"+since+"..HEAD")
	}
	args = append(args, "--")
	if dir != "" {
		args = append(args, dir)
	}
	out, err := r.git(ctx, args...)
	if err != nil {
		return nil, err
	}
	var commits []commit
	for record := range strings.SplitSeq(out, "\x00") {
		hash, message, ok := strings.Cut(record, "\n")
		if !ok {
			continue // The empty record after the last separator.
		}
		subject, body, _ := strings.Cut(message, "\n")
		commits = append(commits, commit{hash, subject, classify(subject, body)})
	}
	return commits, nil
}

// classify returns the kind of a commit: that of its subject, or a greater
// one that a line of its body names.
func classify(subject, body string) kind {
	k := lineKind(subject)
	for line := range strings.Lines(body) {
		// Prose and types of no weight say nothing of the commit.
		if of := lineKind(line); of > kindOther {
			k = max(k, of)
		}
	}
	return k
}

// lineKind returns the kind that one line of a commit message names, and
// kindOther when it names none.
func lineKind(line string) kind {
	switch {
	case breakingPattern.MatchString(line):
		return kindBreaking
	case featurePattern.MatchString(line):
		return kindFeature
	case fixPattern.MatchString(line):
		return kindFix
	case quietPattern.MatchString(line):
		return kindQuiet
	default:
		return kindOther
	}
}

// commitStep returns the step from current that commits call for, and whether
// they call for a release at all.
func commitStep(current version, commits []commit) (s step, needed bool) {
	for _, c := range commits {
		needed = needed || c.kind > kindQuiet
		switch c.kind {
		case kindBreaking:
			s = max(s, current.breaking())
		case kindFeature:
			s = max(s, stepMinor)
		case kindQuiet, kindOther, kindFix:
		}
	}
	return s, needed
}

// tagMessage returns the message of a tag: title, then the subjects of
// commits, grouped by what they do.
func tagMessage(title string, commits []commit) string {
	var groups [kindBreaking + 1]strings.Builder
	for _, c := range commits {
		// A reader of the list has no use for quiet commits apart.
		_, _ = fmt.Fprintf(&groups[max(c.kind, kindOther)], "- %s\n", c.subject)
	}
	var message strings.Builder
	_, _ = fmt.Fprintln(&message, title)
	for _, g := range []struct {
		kind  kind
		title string
	}{
		{kindBreaking, "Breaking changes"},
		{kindFeature, "Features"},
		{kindFix, "Fixes"},
		{kindOther, "Other changes"},
	} {
		if list := groups[g.kind].String(); list != "" {
			_, _ = fmt.Fprintf(&message, "\n%s:\n%s", g.title, list)
		}
	}
	return message.String()
}
