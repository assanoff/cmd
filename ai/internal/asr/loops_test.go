// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package asr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func seg(text string, from, to time.Duration) Segment {
	return Segment{Text: text, StartMs: from.Milliseconds(), EndMs: to.Milliseconds()}
}

func texts(segs []Segment) []string {
	var out []string
	for _, s := range segs {
		out = append(out, s.Text)
	}
	return out
}

// Four segments in a row make a loop whatever their case and punctuation;
// three do not, and segments with no letters never do.
func TestLoops(t *testing.T) {
	var segs []Segment
	for i, text := range []string{
		"Hello.", " to not.", "To not", "TO NOT!", "to not...", "Bye.",
		"la", "la", "la",
		"", "", "", "",
	} {
		segs = append(segs, seg(text, time.Duration(i)*time.Second, time.Duration(i+1)*time.Second))
	}
	got := loops(segs)
	want := []loop{{first: 1, last: 4, text: "to not."}}
	if !slices.Equal(got, want) {
		t.Errorf("loops = %+v, want %+v", got, want)
	}
}

// Words are counted without the labels whisper gives sounds.
func TestSpoken(t *testing.T) {
	for text, want := range map[string]int{
		"Hello, world.":    2,
		"[Music]":          0,
		"(upbeat music)":   0,
		"*music*":          0,
		"[BLANK_AUDIO]":    0,
		"♪":                0,
		"♪ La, la ♪":       2,
		"Oh (laughs) yes":  2,
		"Mike's 200 seats": 3,
	} {
		if got := spoken(text); got != want {
			t.Errorf("spoken(%q) = %d, want %d", text, got, want)
		}
	}
}

// mend decodes a loop's stretch again in window-long calls, each from a
// clean start, and puts what they give in its place on the recording's
// clock; what lies around the loop, words included, stays as it was. The
// last call is a whole window too: the audio goes on past the loop.
func TestMend(t *testing.T) {
	sec := time.Second
	tr := Transcription{
		Language: "en",
		Segments: []Segment{
			seg("Intro.", 0, 4*sec),
			seg("[Music]", 4*sec, 30*sec), seg("[Music]", 30*sec, 60*sec),
			seg("[Music]", 60*sec, 90*sec), seg("[Music]", 90*sec, 100*sec),
			seg("Outro.", 100*sec, 104*sec),
		},
		Words: []Word{
			{Text: "Intro.", StartMs: 0, EndMs: 4000},
			{Text: "[Music]", StartMs: 4000, EndMs: 30000},
			{Text: "Outro.", StartMs: 100000, EndMs: 104000},
		},
	}
	samples := make([]float32, index(110*sec))
	var calls []time.Duration
	decode := func(_ context.Context, s []float32) (Transcription, error) {
		calls = append(calls, duration(len(s)))
		text := fmt.Sprintf("line %d", len(calls))
		return Transcription{
			Segments: []Segment{seg(text, sec, 2*sec)},
			Words:    []Word{{Text: text, StartMs: 1000, EndMs: 2000}},
		}, nil
	}
	var said string
	r := reports{looped: func(text string, times int, from, to time.Duration) {
		said = fmt.Sprintf("%s ×%d %s–%s", text, times, from, to)
	}}
	got, err := mend(context.Background(), samples, tr, decode, r)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[Music] ×4 4s–1m40s"; said != want {
		t.Errorf("reported %q, want %q", said, want)
	}
	if want := []time.Duration{30 * sec, 30 * sec, 30 * sec, 16 * sec}; !slices.Equal(calls, want) {
		t.Errorf("calls of %v, want %v", calls, want)
	}
	wantTexts := []string{"Intro.", "line 1", "line 2", "line 3", "line 4", "Outro."}
	if !slices.Equal(texts(got.Segments), wantTexts) {
		t.Errorf("segments %q, want %q", texts(got.Segments), wantTexts)
	}
	for i, s := range got.Segments {
		if s.Index != int32(i) {
			t.Errorf("segment %d has index %d", i, s.Index)
		}
	}
	if s := got.Segments[2]; s.StartMs != 35000 || s.EndMs != 36000 {
		t.Errorf("line 2 at %d–%d ms, want 35000–36000", s.StartMs, s.EndMs)
	}
	var words []string
	for _, w := range got.Words {
		words = append(words, fmt.Sprintf("%s@%d", w.Text, w.StartMs))
	}
	wantWords := []string{
		"Intro.@0", "line 1@5000", "line 2@35000", "line 3@65000", "line 4@95000", "Outro.@100000",
	}
	if !slices.Equal(words, wantWords) {
		t.Errorf("words %q, want %q", words, wantWords)
	}
	if want := "Intro.line 1line 2line 3line 4Outro."; got.Text != want {
		t.Errorf("text %q, want %q", got.Text, want)
	}
}

// A loop takes along the audio whisper left without words on either side of
// it, having jumped that on its way into the loop and out of it: an ad on
// the radio of 2026-12-07 lost its first 27 seconds so. "♪" says nothing
// and is passed over.
func TestAround(t *testing.T) {
	sec := time.Second
	segs := []Segment{
		seg("Thursday nights at nine.", 0, 3*sec),
		seg("♪", 3*sec, 5*sec),
		seg("Help.", 27*sec, 29*sec), seg("Help.", 29*sec, 31*sec),
		seg("Help.", 31*sec, 33*sec), seg("Help.", 33*sec, 35*sec),
		seg("I can't feed my kids.", 60*sec, 62*sec),
	}
	got := around(segs, loop{first: 2, last: 5, text: "Help."}, 90*sec)
	want := stretch{from: 3 * sec, to: 60 * sec, loop: true, text: "Help.", times: 4}
	if got != want {
		t.Errorf("around = %+v, want %+v", got, want)
	}
}

// A hole is twenty seconds or more with no word: between segments, and in
// a segment stretched over it past what its words can have taken. A pause
// shorter than that is speech, and a sound whisper named is no hole; "♪"
// names nothing.
func TestHoles(t *testing.T) {
	sec := time.Second
	segs := []Segment{
		seg("One two three.", 0, 2*sec),
		seg("Four five.", 15*sec, 17*sec),
		seg("Six seven.", 45*sec, 47*sec),
		seg("your seat today!", 47*sec, 73*sec),
		seg("[Music]", 73*sec, 103*sec),
		seg("♪", 103*sec, 110*sec), seg("♪", 110*sec, 120*sec),
		seg("Eight.", 130*sec, 131*sec),
	}
	got := holes(segs, 140*sec)
	want := []stretch{
		{from: 17 * sec, to: 45 * sec},
		{from: 48*sec + 500*time.Millisecond, to: 73 * sec},
		{from: 103 * sec, to: 130 * sec},
	}
	if !slices.Equal(got, want) {
		t.Errorf("holes = %+v, want %+v", got, want)
	}
}

// A hole decoded again is taken when the call finds gain words more than
// it had, and left as it was when all it finds is a "Thank you." over the
// silence. Either way it is reported, with the words taken.
func TestMendHoles(t *testing.T) {
	sec := time.Second
	tr := Transcription{Segments: []Segment{
		seg("Before.", 0, 2*sec),
		seg("Middle.", 30*sec, 32*sec),
		seg("After.", 60*sec, 62*sec),
	}}
	samples := make([]float32, index(62*sec))
	var calls []time.Duration
	decode := func(_ context.Context, s []float32) (Transcription, error) {
		calls = append(calls, duration(len(s)))
		text := "Thank you."
		if len(calls) == 1 {
			text = "Dad, I hit a home run."
		}
		return Transcription{Segments: []Segment{seg(text, sec, 3*sec)}}, nil
	}
	var said []string
	r := reports{holed: func(from, to time.Duration, words int) {
		said = append(said, fmt.Sprintf("%s–%s %d", from, to, words))
	}}
	got, err := mend(context.Background(), samples, tr, decode, r)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"2s–30s 6", "32s–1m0s 0"}; !slices.Equal(said, want) {
		t.Errorf("reported %q, want %q", said, want)
	}
	if want := []time.Duration{30 * sec, 30 * sec}; !slices.Equal(calls, want) {
		t.Errorf("calls of %v, want %v", calls, want)
	}
	want := []string{"Before.", "Dad, I hit a home run.", "Middle.", "After."}
	if !slices.Equal(texts(got.Segments), want) {
		t.Errorf("segments %q, want %q", texts(got.Segments), want)
	}
	if s := got.Segments[1]; s.StartMs != 3000 || s.Index != 1 {
		t.Errorf("found at %d ms, index %d; want 3000, 1", s.StartMs, s.Index)
	}
}

// Every call is a whole window, the last of a stretch too while the
// recording goes on. What the last one hears past the stretch is left out:
// a segment that starts after it, or lies beyond it by half or more, which
// is the speech after the stretch heard early ("Mike, I can't feed my kids."
// before "I can't feed my kids and the rents do.").
func TestRedoWholeWindows(t *testing.T) {
	sec := time.Second
	samples := make([]float32, index(100*sec))
	var calls []time.Duration
	decode := func(_ context.Context, s []float32) (Transcription, error) {
		calls = append(calls, duration(len(s)))
		return Transcription{Segments: []Segment{
			seg("a", sec, 2*sec), seg("b", 8*sec, 11*sec),
			seg("c", 9*sec, 14*sec), seg("d", 15*sec, 16*sec),
			seg("e", 9*sec, 11*sec),
		}}, nil
	}
	got, err := redo(context.Background(), samples, 0, 40*sec, decode)
	if err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{30 * sec, 30 * sec}; !slices.Equal(calls, want) {
		t.Errorf("calls of %v, want %v", calls, want)
	}
	if want := []string{"a", "b", "c", "d", "e", "a", "b"}; !slices.Equal(texts(got.Segments), want) {
		t.Errorf("segments %q, want %q", texts(got.Segments), want)
	}
}

// A loop that runs to the end is decoded again to the end of the audio,
// whatever times whisper gave its segments. A loop that comes back, inside
// a call or across them, is cut down to its first line, stretched over the
// rest: a window of music after another says "(music)" once.
func TestMendToTheEnd(t *testing.T) {
	sec := time.Second
	var segs []Segment
	for i := range 5 {
		segs = append(segs, seg("Again.", time.Duration(i)*20*sec, time.Duration(i+1)*20*sec+5*sec))
	}
	samples := make([]float32, index(70*sec))
	decode := func(_ context.Context, s []float32) (Transcription, error) {
		var out Transcription
		for i := range 4 {
			out.Segments = append(out.Segments, seg("Same.", time.Duration(i)*sec, time.Duration(i+1)*sec))
		}
		return out, nil
	}
	got, err := mend(context.Background(), samples, Transcription{Segments: segs}, decode, reports{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Segment{{Index: 0, Text: "Same.", StartMs: 0, EndMs: 64000}}
	if !slices.Equal(got.Segments, want) {
		t.Errorf("segments %+v, want %+v", got.Segments, want)
	}
}

// A failed call fails the transcription, and leaves it as it was.
func TestMendFails(t *testing.T) {
	var segs []Segment
	for i := range 4 {
		segs = append(segs, seg("x", time.Duration(i)*time.Second, time.Duration(i+1)*time.Second))
	}
	tr := Transcription{Segments: segs}
	boom := errors.New("boom")
	decode := func(context.Context, []float32) (Transcription, error) {
		return Transcription{}, boom
	}
	samples := make([]float32, index(10*time.Second))
	got, err := mend(context.Background(), samples, tr, decode, reports{})
	if !errors.Is(err, boom) || len(got.Segments) != 4 {
		t.Errorf("got %d segments, %v", len(got.Segments), err)
	}
}
