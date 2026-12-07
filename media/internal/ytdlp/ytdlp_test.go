// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ytdlp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFetchArgs(t *testing.T) {
	for _, c := range []struct {
		name      string
		f         Fetch
		want, not []string
	}{
		{
			"sound",
			Fetch{URLs: []string{"u"}, Dir: "d"},
			[]string{
				"-x --audio-format mp3 --audio-quality 2",
				"--download-archive " + filepath.Join("d", ".fetched-audio"),
				"-f ba/ba/b", "--no-playlist", "--print after_move:filepath",
			},
			[]string{"--force-overwrites"},
		},
		{
			"video in a language",
			Fetch{URLs: []string{"u"}, Dir: "d", Video: true, Lang: "ru"},
			[]string{
				"-f bv*+ba[language^=ru]/bv*+ba/b", "--merge-output-format mp4",
				"--download-archive " + filepath.Join("d", ".fetched-video"),
			},
			[]string{"-x"},
		},
		// Again: past the archive, over the files.
		{
			"again",
			Fetch{URLs: []string{"u"}, Dir: "d", Again: true},
			[]string{"--force-overwrites"},
			[]string{"--download-archive"},
		},
		// The metadata and the picture beside each video, a playlist's own
		// under one hidden name.
		{
			"info and thumbnail",
			Fetch{URLs: []string{"u"}, Dir: "d", Info: true, Thumbnail: true},
			[]string{
				"--write-info-json -o pl_infojson:.playlist",
				"--write-thumbnail --convert-thumbnails jpg -o pl_thumbnail:.playlist-picture",
			},
			nil,
		},
		{
			"neither",
			Fetch{URLs: []string{"u"}, Dir: "d"},
			nil,
			[]string{"--write-info-json", "--write-thumbnail"},
		},
	} {
		args := c.f.Args()
		line := strings.Join(args, " ")
		for _, w := range c.want {
			if !strings.Contains(line, w) {
				t.Errorf("%s: no %q in %s", c.name, w, line)
			}
		}
		for _, n := range c.not {
			if slices.Contains(args, n) {
				t.Errorf("%s: %q in %s", c.name, n, line)
			}
		}
		if !slices.Equal(args[len(args)-2:], []string{"--", "u"}) {
			t.Errorf("%s: the URLs do not end it after --: %s", c.name, line)
		}
	}
}

// The extra arguments come before the "--" that keeps a URL from being read
// as an option, and a listing downloads nothing.
func TestFetchListArgs(t *testing.T) {
	f := Fetch{URLs: []string{"-u"}, Dir: "d", Extra: []string{"--playlist-items", "1-3"}}
	line := strings.Join(f.ListArgs(), " ")
	for _, w := range []string{
		"--simulate --flat-playlist",
		"--print %(playlist_index&{:03d}. |)s%(title)S",
		"--playlist-items 1-3 -- -u",
	} {
		if !strings.Contains(line, w) {
			t.Errorf("no %q in %s", w, line)
		}
	}
}
