// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package pl

import (
	"regexp"
	"strings"
)

var (
	// In free text the time may also trail: "Artist - Track 7:45".
	trailing = regexp.MustCompile(
		`[ \t][\[(]?((?:[0-9]+:)?[0-9]{1,2}:[0-9]{2})[\])]?$`)

	indexPrefix = regexp.MustCompile(`^[0-9]{1,3}[.)][ \t]+`)
)

// Parse pulls every line that reads like a track out of arbitrary text and
// ignores the rest, which is what makes it safe to paste a whole video
// description: a tracklist there sits among prose, links and thanks, with
// the time leading or trailing, with or without an index and brackets.
func Parse(text string) []Chapter {
	var out []Chapter
	for line := range strings.Lines(clean(text)) {
		if ch, ok := track(strings.TrimSpace(line)); ok {
			out = append(out, ch)
		}
	}
	return out
}

// Prose is text without the lines Parse takes: the description a video's
// tracklist sits in, for a .pl that lists the chapters apart from it. Left
// in, a line that opens with a time would be read back as the first chapter,
// and end the description there.
func Prose(text string) string {
	var keep []string
	for line := range strings.Lines(clean(text)) {
		line = strings.TrimSpace(line)
		if _, ok := track(line); !ok {
			keep = append(keep, line)
		}
	}
	return paragraphs(keep)
}

// track reads one line of free text as a track, if it is one.
func track(line string) (Chapter, bool) {
	if line == "" {
		return Chapter{}, false
	}
	if ch, ok := plLine(line); ok {
		return ch, true
	}
	bare := indexPrefix.ReplaceAllString(line, "")
	m := trailing.FindStringSubmatchIndex(bare)
	if m == nil {
		return Chapter{}, false
	}
	start, ok := seconds(bare[m[2]:m[3]])
	if !ok {
		return Chapter{}, false
	}
	title, url := splitLink(bare[:m[0]])
	if title = cleanTitle(title); title == "" {
		return Chapter{}, false
	}
	return Chapter{Start: start, Title: title, URL: url}, true
}
