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
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if ch, ok := plLine(line); ok {
			out = append(out, ch)
			continue
		}
		bare := indexPrefix.ReplaceAllString(line, "")
		m := trailing.FindStringSubmatchIndex(bare)
		if m == nil {
			continue
		}
		start, ok := seconds(bare[m[2]:m[3]])
		if !ok {
			continue
		}
		title, url := splitLink(bare[:m[0]])
		if title = cleanTitle(title); title != "" {
			out = append(out, Chapter{Start: start, Title: title, URL: url})
		}
	}
	return out
}
