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

// mend decodes a loop's stretch again in window-long calls, each from a
// clean start, and puts what they give in its place on the recording's
// clock; what lies around the loop, words included, stays as it was.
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
	seen := func(text string, times int, from, to time.Duration) {
		said = fmt.Sprintf("%s ×%d %s–%s", text, times, from, to)
	}
	got, err := mend(context.Background(), samples, tr, decode, seen)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[Music] ×4 4s–1m40s"; said != want {
		t.Errorf("reported %q, want %q", said, want)
	}
	if want := []time.Duration{30 * sec, 30 * sec, 30 * sec, 6 * sec}; !slices.Equal(calls, want) {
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
	got, err := mend(context.Background(), samples, Transcription{Segments: segs}, decode, nil)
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
	got, err := mend(context.Background(), make([]float32, index(10*time.Second)), tr, decode, nil)
	if !errors.Is(err, boom) || len(got.Segments) != 4 {
		t.Errorf("got %d segments, %v", len(got.Segments), err)
	}
}
