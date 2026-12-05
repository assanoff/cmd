// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package subs reads SubRip and WebVTT transcripts into timed cues: the form
// `ai hear -f srt` writes, and the one a player needs to follow the words
// along with the audio.
package subs

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Cue is one timed line of a transcript.
type Cue struct {
	Start, End time.Duration
	Text       string
}

var (
	stamp = regexp.MustCompile(`(?:([0-9]+):)?([0-9]{1,2}):([0-9]{2})[,.]([0-9]{1,3})`)
	tags  = regexp.MustCompile(`<[^>]*>`)
)

// Parse reads the cues of a SubRip or WebVTT document. Blocks without a
// timing line — the WEBVTT header, NOTE and STYLE blocks, stray text — are
// skipped, and so are cues whose text is empty once markup is stripped.
func Parse(text string) []Cue {
	text = strings.TrimPrefix(text, string(rune(0xFEFF)))
	text = strings.ReplaceAll(text, "\r", "")

	var cues []Cue
	for block := range strings.SplitSeq(text, "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		for i, line := range lines {
			if !strings.Contains(line, "-->") {
				continue
			}
			from, to, _ := strings.Cut(line, "-->")
			start, ok1 := parseStamp(from)
			end, ok2 := parseStamp(to)
			if !ok1 || !ok2 {
				break
			}
			words := tags.ReplaceAllString(strings.Join(lines[i+1:], " "), "")
			words = strings.Join(strings.Fields(words), " ")
			if words != "" {
				cues = append(cues, Cue{Start: start, End: end, Text: words})
			}
			break
		}
	}
	return cues
}

// parseStamp reads "01:02:03,456", "01:02:03.456" or "02:03.456"; a VTT
// cue's settings after the time are ignored.
func parseStamp(s string) (time.Duration, bool) {
	m := stamp.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1]) // empty when the hours are left out
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	frac := (m[4] + "00")[:3]
	ms, _ := strconv.Atoi(frac)
	d := time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute +
		time.Duration(sec)*time.Second + time.Duration(ms)*time.Millisecond
	return d, true
}
