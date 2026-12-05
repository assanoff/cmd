// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package pl reads and writes tracklists: the .pl descriptor that sits beside
// an episode, and the timestamped lines a video description carries.
//
// A .pl file is a title, a description and a list of chapters:
//
//	Late Set 12
//
//	Recorded at home, one take.
//
//	1. 0:00:00 Trouble Funk — Pump Me Up
//	2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx
//
// The first line is the title. A line that starts with a timestamp, after an
// optional index, is a chapter; the lines before the first chapter are the
// description. The blank lines are for people: older files carry them and
// newer ones may not, and both read the same.
package pl

import (
	"bytes"
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Chapter is one entry of a tracklist.
type Chapter struct {
	Start time.Duration
	Title string
	URL   string // a link the line ended with, if any
}

// Doc is a parsed .pl file.
type Doc struct {
	Title       string
	Description string
	Chapters    []Chapter
}

var (
	// A chapter line of a .pl: the time leads, after an optional index.
	// "1. 0:04:35 Artist — Track", "0:04:35 Artist — Track", "[04:35] ...".
	leading = regexp.MustCompile(
		`^(?:[0-9]{1,3}[.)][ \t]+)?[\[(]?((?:[0-9]+:)?[0-9]{1,2}:[0-9]{2})[\])]?(?:[ \t]+|$)`)

	// In free text the time may also trail: "Artist - Track 7:45".
	trailing = regexp.MustCompile(
		`[ \t][\[(]?((?:[0-9]+:)?[0-9]{1,2}:[0-9]{2})[\])]?$`)

	indexPrefix = regexp.MustCompile(`^[0-9]{1,3}[.)][ \t]+`)
	link        = regexp.MustCompile(`https?://[^ \t]+`)
	leadJunk    = regexp.MustCompile(`^[ \t\-–—:.)\]]+`)
	trailJunk   = regexp.MustCompile(`[ \t\-–—:.(\[]+$`)
	spaces      = regexp.MustCompile(`[ \t]+`)
)

// ParsePL reads a .pl descriptor.
//
// Older files depend on a four-line preamble — title, blank, description,
// blank — and were read by position, so a missing blank line cost the first
// two chapters. Here a line is a chapter by its shape, not its position, and
// those files read exactly as before. A description line that merely ends in
// a time ("Recorded live at 21:30") stays a description: in a .pl the time of
// a chapter leads.
func ParsePL(text string) Doc {
	var doc Doc
	var desc []string
	titled := false
	for line := range strings.Lines(clean(text)) {
		line = strings.TrimSpace(line)
		if !titled {
			if line == "" {
				continue
			}
			doc.Title, titled = line, true
			continue
		}
		if ch, ok := plLine(line); ok {
			doc.Chapters = append(doc.Chapters, ch)
			continue
		}
		if len(doc.Chapters) == 0 {
			desc = append(desc, line)
		}
	}
	doc.Description = paragraphs(desc)
	return doc
}

// plLine reads one chapter line of a .pl.
func plLine(line string) (Chapter, bool) {
	m := leading.FindStringSubmatchIndex(line)
	if m == nil {
		return Chapter{}, false
	}
	start, ok := seconds(line[m[2]:m[3]])
	if !ok {
		return Chapter{}, false
	}
	title, url := splitLink(line[m[1]:])
	title = dash(cleanTitle(title))
	if title == "" {
		return Chapter{}, false
	}
	return Chapter{Start: start, Title: title, URL: url}, true
}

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

// Order sorts the chapters by time and drops every one that does not move
// forward. A repeated timestamp makes a zero-length chapter, which players
// render as a glitch rather than an error, so the caller is handed what was
// dropped to say so.
func Order(chs []Chapter) (kept, dropped []Chapter) {
	sorted := slices.Clone(chs)
	slices.SortStableFunc(sorted, func(a, b Chapter) int {
		return cmp.Compare(a.Start, b.Start)
	})
	for _, c := range sorted {
		if len(kept) > 0 && c.Start <= kept[len(kept)-1].Start {
			dropped = append(dropped, c)
			continue
		}
		kept = append(kept, c)
	}
	return kept, dropped
}

// Format writes a descriptor in the shape ParsePL reads and older readers
// expect: the title, a blank, the description, a blank, then one numbered
// chapter per line.
func Format(doc Doc) []byte {
	var b bytes.Buffer
	b.WriteString(oneLine(doc.Title) + "\n\n")
	desc := strings.TrimSpace(doc.Description)
	if desc == "" {
		desc = fmt.Sprintf("%d chapters", len(doc.Chapters))
		if len(doc.Chapters) == 1 {
			desc = "1 chapter"
		}
	}
	b.WriteString(desc + "\n\n")
	for i, c := range doc.Chapters {
		fmt.Fprintf(&b, "%d. %s %s", i+1, Stamp(c.Start), oneLine(c.Title))
		if c.URL != "" {
			b.WriteString(" " + c.URL)
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// Stamp writes a time as H:MM:SS, the form a tracklist line carries.
func Stamp(d time.Duration) string {
	s := int64(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
}

// seconds reads "MM:SS" or "H:MM:SS".
func seconds(ts string) (time.Duration, bool) {
	parts := strings.Split(ts, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var total int64
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 || (i > 0 && n > 59) {
			return 0, false
		}
		total = total*60 + n
	}
	return time.Duration(total) * time.Second, true
}

// splitLink takes a trailing link off a title, so "Artist — Track https://…"
// names the track and keeps the link for the chapter.
func splitLink(s string) (title, url string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, " \t"); i >= 0 {
		if last := s[i+1:]; link.MatchString(last) && link.FindString(last) == last {
			return s[:i], last
		}
	}
	if link.FindString(s) == s && s != "" {
		return "", s
	}
	return s, ""
}

func cleanTitle(t string) string {
	t = link.ReplaceAllString(t, "")
	t = leadJunk.ReplaceAllString(t, "")
	t = trailJunk.ReplaceAllString(t, "")
	t = spaces.ReplaceAllString(t, " ")
	return strings.TrimSpace(t)
}

// dash writes "Artist - Track" as "Artist — Track", the way every feed has
// named its chapters so far; a title that already has an em dash is left as
// it is.
func dash(t string) string {
	if strings.Contains(t, " — ") {
		return t
	}
	return strings.Replace(t, " - ", " — ", 1)
}

// clean drops a byte order mark and carriage returns: files written on
// Windows carry both, and neither belongs in a title.
func clean(text string) string {
	text = strings.TrimPrefix(text, string(rune(0xFEFF)))
	return strings.ReplaceAll(text, "\r", "")
}

// paragraphs joins description lines, keeping one blank line between
// paragraphs and none at either end.
func paragraphs(lines []string) string {
	var out []string
	for _, l := range lines {
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
