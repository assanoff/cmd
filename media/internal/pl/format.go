// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package pl

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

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

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
