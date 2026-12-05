// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package library

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func talkShow(t *testing.T, conf string) *Show {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"K_Chat", "WCTR", "WCTR_Stories", "Mix [abc]"} {
		write(t, filepath.Join(root, "talk", name+".mp3"), fakeMP3(), time.Time{})
	}
	if conf != "" {
		write(t, filepath.Join(root, "talk", ShowConfig), []byte(conf), time.Time{})
	}
	lib, err := Open(root, Config{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := lib.Show("talk")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func bases(eps []*Episode) []string {
	var out []string
	for _, e := range eps {
		out = append(out, e.Base)
	}
	slices.Sort(out)
	return out
}

func TestMark(t *testing.T) {
	s := talkShow(t, "")
	for _, c := range []struct {
		name, list string
		want       []string
		unmatched  int
	}{
		{"commented out marks nothing", "# K_Chat  # GTA IV, 1:00:00\n# WCTR\n", nil, 0},
		{"a name, its title after a #", "K_Chat   # GTA IV, 1:00:00\n", []string{"K_Chat"}, 0},
		{"with its extension", "WCTR.mp3\n", []string{"WCTR"}, 0},
		{"a pattern", "WCTR*\n", []string{"WCTR", "WCTR_Stories"}, 0},
		{"everything", "*", []string{"K_Chat", "Mix [abc]", "WCTR", "WCTR_Stories"}, 0},
		{"brackets taken literally", "Mix [abc]\r\n", []string{"Mix [abc]"}, 0},
		{"a byte order mark", string(rune(0xFEFF)) + "K_Chat\n", []string{"K_Chat"}, 0},
		{"a typo is reported", "K_Chatt\nWCTR\n", []string{"WCTR"}, 1},
	} {
		m := s.mark(c.list)
		if got := bases(m.Episodes); !slices.Equal(got, c.want) {
			t.Errorf("%s: marked %q, want %q", c.name, got, c.want)
		}
		if len(m.Unmatched) != c.unmatched {
			t.Errorf("%s: unmatched %q", c.name, m.Unmatched)
		}
	}
}

func TestUnlisted(t *testing.T) {
	s := talkShow(t, "")
	list := "# The episodes to transcribe.\n\n# K_Chat  # 1:00\nWCTR  # 2:00\n"
	if got := bases(s.Unlisted(list)); !slices.Equal(got, []string{"Mix [abc]", "WCTR_Stories"}) {
		t.Errorf("unlisted = %q", got)
	}
	if got := s.Unlisted("*\n"); len(got) != 0 {
		t.Errorf("a list marking everything leaves %q out", bases(got))
	}
}

// The recogniser is told the language only when the show states it: the
// en-us every feed falls back on would be a guess passed off as a fact.
func TestSpeech(t *testing.T) {
	if got := talkShow(t, "").Settings; got.Speech != "" || got.Language != "en-us" {
		t.Errorf("default: speech %q, language %q", got.Speech, got.Language)
	}
	if got := talkShow(t, "LANGUAGE=ru-RU\n").Settings.Speech; got != "ru" {
		t.Errorf("speech = %q, want ru", got)
	}
}
