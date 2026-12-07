// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package asr

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	bmodel "github.com/ardanlabs/kronk/sdk/bucky/model"
)

// Whisper decodes each window of audio with the text before it as a prompt,
// and on music above all that can trap it: one line comes out window after
// window, to the end of the recording, and whatever was said meanwhile is
// lost. The SDK has no switch for the prompt, but a call of its own starts
// without one. So a loop is mended by decoding its stretch again, in calls a
// window long, each of which has nothing to repeat.
const (
	// loopRun is how many segments in a row with the same text make a loop.
	// Speech hardly says one line four times running; a chorus that does is
	// only decoded again, which costs time and loses nothing.
	loopRun = 4

	// window is the length of a call a loop is decoded again in: whisper's
	// own window, so that no call has text of its own to condition on.
	window = 30 * time.Second
)

// Word is re-exported for the same reason as Segment.
type Word = bmodel.Word

// loop is a run of segments, first to last, that say the same thing.
type loop struct {
	first, last int
	text        string
}

// decoder is one call of the model on a stretch of samples, starting afresh.
type decoder func(ctx context.Context, samples []float32) (Transcription, error)

// loops finds the runs of loopRun or more segments with the same text.
func loops(segs []Segment) []loop {
	var out []loop
	for i := 0; i < len(segs); {
		key := sameness(segs[i].Text)
		j := i
		for j+1 < len(segs) && key != "" && sameness(segs[j+1].Text) == key {
			j++
		}
		if j-i+1 >= loopRun {
			out = append(out, loop{first: i, last: j, text: strings.TrimSpace(segs[i].Text)})
		}
		i = j + 1
	}
	return out
}

// sameness is what two segments must share to be the same line: their
// letters and digits, whatever the case and the punctuation.
func sameness(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mend decodes the stretch of each loop again and puts what comes out in its
// place, reporting each one through seen when it is set. Words, when asked
// for, follow their segments.
func mend(ctx context.Context, samples []float32, tr Transcription, decode decoder,
	seen func(text string, times int, from, to time.Duration),
) (Transcription, error) {
	found := loops(tr.Segments)
	if len(found) == 0 {
		return tr, nil
	}
	total := duration(len(samples))
	var segs []Segment
	var words []Word
	next := 0
	keep := func(from, to time.Duration) {
		for _, w := range tr.Words {
			if at := ms(w.StartMs); at >= from && at < to {
				words = append(words, w)
			}
		}
	}
	prev := time.Duration(0)
	for _, l := range found {
		from := min(ms(tr.Segments[l.first].StartMs), total)
		to := total
		if l.last+1 < len(tr.Segments) {
			to = max(from, min(ms(tr.Segments[l.last].EndMs), total))
		}
		if seen != nil {
			seen(l.text, l.last-l.first+1, from, to)
		}
		segs = append(segs, tr.Segments[next:l.first]...)
		keep(prev, from)
		again, err := redo(ctx, samples, from, to, decode)
		if err != nil {
			return tr, err
		}
		segs = append(segs, again.Segments...)
		words = append(words, again.Words...)
		next, prev = l.last+1, to
	}
	segs = append(segs, tr.Segments[next:]...)
	keep(prev, total+time.Second)

	var text strings.Builder
	for i := range segs {
		segs[i].Index = int32(i)
		text.WriteString(segs[i].Text)
	}
	tr.Segments, tr.Words, tr.Text = segs, words, strings.TrimSpace(text.String())
	return tr, nil
}

// redo decodes from..to again in calls a window long, and joins what they
// give on the recording's own clock. A loop that comes back, inside a call
// or across them, is cut down to its first line.
func redo(ctx context.Context, samples []float32, from, to time.Duration, decode decoder) (Transcription, error) {
	var out Transcription
	for start := from; start < to; start += window {
		end := min(start+window, to)
		piece := samples[index(start):index(end)]
		if duration(len(piece)) < time.Second {
			break
		}
		tr, err := decode(ctx, piece)
		if err != nil {
			return out, err
		}
		shift := start.Milliseconds()
		for _, s := range tr.Segments {
			s.StartMs, s.EndMs = s.StartMs+shift, s.EndMs+shift
			out.Segments = append(out.Segments, s)
		}
		for _, w := range tr.Words {
			w.StartMs, w.EndMs = w.StartMs+shift, w.EndMs+shift
			out.Words = append(out.Words, w)
		}
	}
	out.Segments = collapse(out.Segments)
	return out, nil
}

// collapse keeps the first segment of each loop that remains, stretched to
// where the loop ended.
func collapse(segs []Segment) []Segment {
	found := loops(segs)
	for _, l := range slices.Backward(found) {
		segs[l.first].EndMs = segs[l.last].EndMs
		segs = slices.Delete(segs, l.first+1, l.last+1)
	}
	return segs
}

func ms(v int64) time.Duration { return time.Duration(v) * time.Millisecond }

func duration(n int) time.Duration {
	return time.Duration(n) * time.Second / sampleRate
}

// index is the sample at d.
func index(d time.Duration) int {
	return int(d * sampleRate / time.Second)
}
