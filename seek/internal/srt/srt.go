// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package srt reads the timed cues of a SubRip or WebVTT transcript: the
// files "ai hear" leaves beside the media.
//
// It reads and never writes, which is all an index needs. ai has a parser of
// its own that also writes; the two programs share the file format, not code.
package srt

import (
	"strconv"
	"strings"
	"time"
)

// Cue is one timed stretch of text.
type Cue struct {
	Start, End time.Duration
	Text       string // its lines joined by a space
}

// Parse returns the cues of a transcript, in file order. A block without a
// timing line — the WEBVTT header, a NOTE, a STYLE — is not a cue and is
// skipped, and so is a cue whose times cannot be read.
func Parse(text string) []Cue {
	text = strings.ReplaceAll(text, "\r\n", "\n")

	var cues []Cue
	for block := range strings.SplitSeq(text, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		at := -1
		for i, line := range lines {
			if strings.Contains(line, "-->") {
				at = i
				break
			}
		}
		if at < 0 {
			continue
		}
		start, end, ok := timing(lines[at])
		if !ok {
			continue
		}
		var words []string
		for _, line := range lines[at+1:] {
			if line = strings.TrimSpace(line); line != "" {
				words = append(words, line)
			}
		}
		cues = append(cues, Cue{Start: start, End: end, Text: strings.Join(words, " ")})
	}
	return cues
}

// timing reads "start --> end". WebVTT may follow the end with cue settings
// ("00:01.000 --> 00:04.000 align:start"), so only the first field after the
// arrow is a time.
func timing(line string) (start, end time.Duration, ok bool) {
	from, rest, _ := strings.Cut(line, "-->")
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0, 0, false
	}
	start, ok1 := stamp(strings.TrimSpace(from))
	end, ok2 := stamp(fields[0])
	return start, end, ok1 && ok2
}

// stamp reads HH:MM:SS,mmm and the WebVTT spellings of the same thing: the
// separator may be a comma or a period, the milliseconds and the hours may be
// missing.
func stamp(s string) (time.Duration, bool) {
	clock, frac, _ := strings.Cut(strings.ReplaceAll(s, ",", "."), ".")
	fields := strings.Split(clock, ":")
	if len(fields) < 2 || len(fields) > 3 {
		return 0, false
	}

	var total time.Duration
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return 0, false
		}
		total = total*60 + time.Duration(n)*time.Second
	}
	if frac != "" {
		// Three digits exactly, so "5" reads as 500ms.
		frac = (frac + "00")[:3]
		n, err := strconv.Atoi(frac)
		if err != nil {
			return 0, false
		}
		total += time.Duration(n) * time.Millisecond
	}
	return total, true
}
