// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// HearList is the file of a show that marks the episodes to transcribe, one
// per line. A line names an episode with or without its .mp3, or is a
// pattern: * for every episode, WCTR* for some. A # starts a comment, so a
// list of every episode, each behind a #, marks nothing until some are
// uncommented.
//
// It is a list rather than a yes in fm.conf because transcribing costs real
// time, and a show is rarely all speech: in a library of radio stations only
// the talk stations are worth it.
const HearList = "fm.hear"

// Marked is what a show's fm.hear selects.
type Marked struct {
	Episodes  []*Episode // in the show's order
	Unmatched []string   // the lines that name no episode, as "fm.hear:3: name"
}

// Marked reads the show's fm.hear. A show without one marks nothing.
func (s *Show) Marked() (Marked, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, HearList))
	if errors.Is(err, fs.ErrNotExist) {
		return Marked{}, nil
	}
	if err != nil {
		return Marked{}, err
	}
	return s.mark(string(b)), nil
}

func (s *Show) mark(text string) Marked {
	var m Marked
	picked := map[*Episode]bool{}
	for i, line := range strings.Split(text, "\n") {
		name := listName(line)
		if name == "" {
			continue
		}
		hit := false
		for _, e := range s.Episodes {
			if matches(name, e.Base) {
				picked[e], hit = true, true
			}
		}
		if !hit {
			m.Unmatched = append(m.Unmatched,
				fmt.Sprintf("%s:%d: %s", HearList, i+1, name))
		}
	}
	for _, e := range s.Episodes {
		if picked[e] {
			m.Episodes = append(m.Episodes, e)
		}
	}
	return m
}

// Unlisted returns the episodes a fm.hear does not mention at all: selected
// by no line and named by no commented one. Adding them, commented, lets a
// list edited by hand learn of new episodes without losing its marks.
func (s *Show) Unlisted(text string) []*Episode {
	named := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if name := listName(strings.TrimLeft(line, "# \t")); name != "" {
			named[name] = true
		}
	}
	marked := s.mark(text)
	var out []*Episode
	for _, e := range s.Episodes {
		if !named[e.Base] && !slices.Contains(marked.Episodes, e) {
			out = append(out, e)
		}
	}
	return out
}

// listName is the entry a line holds: the text before a #, without the
// extension an episode may be written with.
func listName(line string) string {
	if i := strings.IndexByte(line, '#'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, string(rune(0xFEFF))))
	if isAudio(line) {
		line = strings.TrimSuffix(line, filepath.Ext(line))
	}
	return line
}

// matches reports whether an entry names an episode. A name is compared as
// it is first: files named after videos carry [brackets], which a pattern
// would read as a character class.
func matches(name, base string) bool {
	if name == base {
		return true
	}
	ok, err := path.Match(name, base)
	return err == nil && ok
}
