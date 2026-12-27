// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package see

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCovers(t *testing.T) {
	tests := []struct {
		name        string
		whole, part string
		want        bool
	}{
		{"the same", "a\nb", "a\nb", true},
		{"a line typed", "a\nx\nb", "a\nb", true},
		{"indentation differs", "if x {\n\treturn 1\n}", "if x {\nreturn 1\n}", true},
		{"blank lines differ", "a\n\nb", "a\nb", true},
		{"a line gone", "a\nb", "a\nx\nb", false},
		{"order differs", "b\na", "a\nb", false},
		{"a repeated line needs two", "}\na", "}\n}", false},
		{"scrolled on", "b\nc\nd", "a\nb\nc", false},
	}
	for _, tt := range tests {
		if got := covers(tt.whole, tt.part); got != tt.want {
			t.Errorf("%s: covers = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestStates(t *testing.T) {
	readings := []string{
		"## Plan\n\n- one",        // 0s: the next covers it
		"## Plan\n\n- one\n- two", // 10s
		"## Plan\n\n- one\n- two", // 20s: the same
		"",                        // 30s: nothing on the screen
		"```go\nx := 1\n```\n",    // 40s: another screen, no heading
		"# Title",                 // 50s: a first-level heading
	}

	tests := []struct {
		format string
		want   string
	}{
		{"md", "## Plan [00:00:00]\n\n- one\n- two\n" +
			"\n## [00:00:40]\n\n```go\nx := 1\n```\n" +
			"\n## Title [00:00:50]\n\n"},
		{"json", `[
  {
    "at": "00:00:00",
    "seconds": 0,
    "text": "## Plan\n\n- one\n- two"
  },
  {
    "at": "00:00:40",
    "seconds": 40,
    "text": "` + "```go\\nx := 1\\n```" + `"
  },
  {
    "at": "00:00:50",
    "seconds": 50,
    "text": "# Title"
  }
]
`},
	}
	for _, tt := range tests {
		var out strings.Builder
		s := &states{w: &out, format: tt.format}
		for i, text := range readings {
			if err := s.add(time.Duration(i)*10*time.Second, text); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.close(); err != nil {
			t.Fatal(err)
		}
		if out.String() != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.format, out.String(), tt.want)
		}
		if s.n != 3 {
			t.Errorf("%s: %d states, want 3", tt.format, s.n)
		}
	}
}

// film is a video of one picture a second. Each second names the slide on
// the screen; the camera, a block in the corner, flickers every second.
func film(slides ...int) [][]uint8 {
	sigs := make([][]uint8, len(slides))
	for t, slide := range slides {
		sig := make([]uint8, sigSize)
		// The slide: a band of 40 cells whose row says which slide it is.
		for c := range 40 {
			sig[slide*sigCols+10+c] = 200
		}
		// The camera: 6 by 6 cells that change every second.
		for r := range 6 {
			for c := range 6 {
				sig[(35+r)*sigCols+70+c] = uint8(60 + 100*(t%2))
			}
		}
		sigs[t] = sig
	}
	return sigs
}

func TestScreens(t *testing.T) {
	var slides []int
	for _, run := range []struct{ slide, seconds int }{{1, 30}, {2, 1}, {3, 12}} {
		for range run.seconds {
			slides = append(slides, run.slide)
		}
	}
	sigs := film(slides...)

	mask := busy(sigs)
	if !mask[37*sigCols+72] {
		t.Error("the camera is not busy")
	}
	if mask[1*sigCols+20] {
		t.Error("the slide is busy")
	}

	got := screens(sigs, mask)
	want := []screen{{0, 29}, {30, 30}, {31, 42}}
	if !slices.Equal(got, want) {
		t.Errorf("screens = %v, want %v", got, want)
	}

	// Without the mask the camera makes every second a screen of its own.
	if n := len(screens(sigs, make([]bool, sigSize))); n != len(sigs) {
		t.Errorf("%d screens with the camera counted, want %d", n, len(sigs))
	}
}

func TestBusyShortVideo(t *testing.T) {
	if slices.Contains(busy(film(1, 1, 1, 1)), true) {
		t.Error("four seconds are enough to call a cell busy")
	}
}

func TestPick(t *testing.T) {
	all := []screen{
		{0, 60},   // a slide
		{61, 61},  // a transition
		{62, 68},  // 6 s after the last reading, but it stood for 6 s
		{69, 72},  // 4 s after the last reading, and stood for 3 s
		{73, 75},  // stood 2 s, 7 s after the last reading
		{76, 200}, // a slide
	}
	tests := []struct {
		every, still float64
		want         []screen
	}{
		{10, 2, []screen{{0, 60}, {62, 68}, {76, 200}}},
		{5, 2, []screen{{0, 60}, {62, 68}, {69, 72}, {76, 200}}},
		{1, 0, all},
		{10, 500, []screen{{76, 200}}}, // nothing stood so long: the longest
	}
	for _, tt := range tests {
		got := pick(all, tt.every, tt.still)
		if !slices.Equal(got, tt.want) {
			t.Errorf("every %g, still %g: %v, want %v", tt.every, tt.still, got, tt.want)
		}
	}
}

func TestScreenAt(t *testing.T) {
	if got := (screen{10, 20}).at(); got != 19500*time.Millisecond {
		t.Errorf("a screen of 10 s is read at %v, want 19.5s", got)
	}
	if got := (screen{10, 10}).at(); got != 10*time.Second {
		t.Errorf("a screen of a second is read at %v, want 10s", got)
	}
}

func TestIsVideo(t *testing.T) {
	for in, want := range map[string]bool{
		"a.mp4": true, "A.MKV": true, "dir/b.webm": true,
		"a.png": false, "-": false, "mp4": false,
	} {
		if got := isVideo(in); got != want {
			t.Errorf("isVideo(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestGuard(t *testing.T) {
	stopped := false
	g := &guard{stop: func() { stopped = true }}

	// In pieces, as a model streams it.
	answer := "## RAM\n\n| a | b |\n" + strings.Repeat("|  |  |\n", 20) + "the end\n"
	for i := 0; i < len(answer); i += 7 {
		if _, err := g.Write([]byte(answer[i:min(i+7, len(answer))])); err != nil {
			t.Fatal(err)
		}
	}
	if !stopped || !g.looped {
		t.Fatal("twenty rows alike did not stop the model")
	}
	if got, want := g.text(), "## RAM\n\n| a | b |\n|  |  |"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}

	// Ten blocks closing one after another are not a line repeated.
	g = &guard{stop: func() { t.Error("code stopped the model") }}
	code := ""
	for depth := 9; depth >= 0; depth-- {
		code += strings.Repeat("\t", depth) + "}\n"
	}
	if _, err := g.Write([]byte(code)); err != nil {
		t.Fatal(err)
	}
	if got := g.text(); got != strings.TrimRight(code, "\n") {
		t.Errorf("text = %q", got)
	}
}
