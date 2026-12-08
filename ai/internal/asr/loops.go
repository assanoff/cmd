// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package asr

import (
	"cmp"
	"context"
	"math"
	"regexp"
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
//
// Whisper also jumps audio, with a loop or without one: on its way into a
// loop, and over the music bed of an ad, a stretch comes back with no words,
// or as one line stretched over it, while a call of its own hears the
// speech there. Such a hole is decoded again the same way.
const (
	// loopRun is how many segments in a row with the same text make a loop.
	// Speech hardly says one line four times running; a chorus that does is
	// only decoded again, which costs time and loses nothing.
	loopRun = 4

	// window is the length of a call a stretch is decoded again in:
	// whisper's own window, so that no call has text of its own to condition
	// on. Every call is a whole window, even at the end of a stretch: a
	// shorter one was seen to give the first line it heard and nothing more.
	window = 30 * time.Second

	// hole is how long a stretch must go without a word to be decoded
	// again. Shorter silences are the pauses of speech; on the recordings
	// this was measured on, a hole of 20 s or more was music, silence, or an
	// ad whisper had jumped.
	hole = 20 * time.Second

	// gain is how many words more than it had a hole must give to be taken.
	// A call over silence or music makes up a "Thank you." of its own, and a
	// hole left empty is better than one filled with that.
	gain = 4

	// wordTime is how long a word is taken to last in a segment stretched
	// over a hole, which says no better than that where its words stop.
	wordTime = 500 * time.Millisecond
)

// Word is re-exported for the same reason as Segment.
type Word = bmodel.Word

// loop is a run of segments, first to last, that say the same thing.
type loop struct {
	first, last int
	text        string
}

// stretch is a part of the recording to decode again: a loop with the audio
// whisper left without words on either side of it, or a hole.
type stretch struct {
	from, to time.Duration
	// loop says it is a loop, whose text is replaced whatever comes back;
	// a hole keeps its own unless the new text gains enough words.
	loop  bool
	text  string
	times int
}

// reports are told what mend does; either may be nil.
type reports struct {
	looped func(text string, times int, from, to time.Duration)
	holed  func(from, to time.Duration, words int)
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
			text := strings.TrimSpace(segs[i].Text)
			out = append(out, loop{first: i, last: j, text: text})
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

// label is what whisper writes for a sound rather than a word: [Music],
// (upbeat music), *music*.
var label = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|\*[^*]*\*`)

// spoken counts the words of a text, its labels left out.
func spoken(text string) int {
	return len(strings.FieldsFunc(label.ReplaceAllString(text, " "), notWord))
}

// notWord is what separates words; an apostrophe belongs to its word.
func notWord(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’'
}

// around is the stretch a loop is decoded again over: from where the
// segment before it ends to where the one after it starts. Whisper tends to
// jump audio on its way into a loop, and what it jumped is lost unless the
// loop takes it along. Segments with no letters at all, like "♪", are
// passed over as saying nothing.
func around(segs []Segment, l loop, total time.Duration) stretch {
	from := time.Duration(0)
	for i := l.first - 1; i >= 0; i-- {
		if sameness(segs[i].Text) != "" {
			from = ms(segs[i].EndMs)
			break
		}
	}
	from = min(from, ms(segs[l.first].StartMs), total)
	to := total
	for i := l.last + 1; i < len(segs); i++ {
		if sameness(segs[i].Text) != "" {
			to = ms(segs[i].StartMs)
			break
		}
	}
	return stretch{
		from:  from,
		to:    min(max(to, from), total),
		loop:  true,
		text:  l.text,
		times: l.last - l.first + 1,
	}
}

// holes finds the stretches of hole or more with no word in them: between
// segments, before the first and after the last, and inside a segment
// stretched over one, after the time its few words can have taken. A
// segment of labels alone, like "[Music]", is no hole: whisper heard a sound
// there and said which. One with no letters at all, like "♪", says nothing.
func holes(segs []Segment, total time.Duration) []stretch {
	var out []stretch
	add := func(from, to time.Duration) {
		if to = min(to, total); to-from >= hole {
			out = append(out, stretch{from: from, to: to})
		}
	}
	end := time.Duration(0)
	for _, s := range segs {
		if sameness(s.Text) == "" {
			continue
		}
		from, to := ms(s.StartMs), ms(s.EndMs)
		add(end, from)
		if n := spoken(s.Text); n > 0 && to-from >= hole &&
			to-from > time.Duration(n)*4*time.Second {
			add(from+max(time.Second, time.Duration(n)*wordTime), to)
		}
		end = max(end, to)
	}
	add(end, total)
	return out
}

// merge joins the stretches that overlap or touch. A stretch with a loop in
// it is a loop.
func merge(found []stretch) []stretch {
	slices.SortFunc(found, func(a, b stretch) int {
		return cmp.Compare(a.from, b.from)
	})
	var out []stretch
	for _, s := range found {
		if n := len(out); n > 0 && s.from <= out[n-1].to {
			last := &out[n-1]
			last.to = max(last.to, s.to)
			if s.loop && !last.loop {
				last.loop, last.text, last.times = true, s.text, s.times
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// mend decodes the stretch of each loop again and puts what comes out in its
// place, and does the same for each hole where the new text gains enough
// words. Words, when asked for, follow their segments.
func mend(ctx context.Context, samples []float32, tr Transcription, decode decoder,
	r reports,
) (Transcription, error) {
	total := duration(len(samples))
	var found []stretch
	for _, l := range loops(tr.Segments) {
		found = append(found, around(tr.Segments, l, total))
	}
	found = merge(append(found, holes(tr.Segments, total)...))
	if len(found) == 0 {
		return tr, nil
	}

	segs, words := tr.Segments, tr.Words
	for _, s := range found {
		if s.loop && r.looped != nil {
			r.looped(s.text, s.times, s.from, s.to)
		}
		again, err := redo(ctx, samples, s.from, s.to, decode)
		if err != nil {
			return tr, err
		}
		if !s.loop {
			n := gained(segs, s, again)
			if r.holed != nil {
				r.holed(s.from, s.to, n)
			}
			if n == 0 {
				continue
			}
		}
		if s.to >= total {
			// Whisper times the segments of its last window as it likes,
			// past the end of the audio too; they are all in the stretch.
			s.to = time.Duration(math.MaxInt64)
		}
		segs, words = replace(segs, words, s, again)
	}

	slices.SortStableFunc(segs, func(a, b Segment) int {
		return cmp.Compare(a.StartMs, b.StartMs)
	})
	slices.SortStableFunc(words, func(a, b Word) int {
		return cmp.Compare(a.StartMs, b.StartMs)
	})
	var text strings.Builder
	for i := range segs {
		segs[i].Index = int32(i)
		text.WriteString(segs[i].Text)
	}
	tr.Segments, tr.Words, tr.Text = segs, words, strings.TrimSpace(text.String())
	return tr, nil
}

// gained is how many words a hole decoded again says, when that is at least
// gain more than the segments that start in it said; otherwise 0, and the
// hole stays as it was.
func gained(segs []Segment, s stretch, again Transcription) int {
	n := 0
	for _, g := range again.Segments {
		n += spoken(g.Text)
	}
	had := 0
	for _, g := range segs {
		if at := ms(g.StartMs); at >= s.from && at < s.to {
			had += spoken(g.Text)
		}
	}
	if n-had < gain {
		return 0
	}
	return n
}

// replace puts what was decoded again over s in place of what was there: the
// segments and words that start inside s go, and a segment that runs into s
// from before is cut short where s begins.
func replace(segs []Segment, words []Word, s stretch, again Transcription) ([]Segment, []Word) {
	var out []Segment
	for _, g := range segs {
		at := ms(g.StartMs)
		if at >= s.from && at < s.to {
			continue
		}
		if at < s.from && ms(g.EndMs) > s.from {
			g.EndMs = s.from.Milliseconds()
		}
		out = append(out, g)
	}
	var kept []Word
	for _, w := range words {
		if at := ms(w.StartMs); at < s.from || at >= s.to {
			kept = append(kept, w)
		}
	}
	return append(out, again.Segments...), append(kept, again.Words...)
}

// redo decodes from..to again in calls a window long, and joins what they
// give on the recording's own clock. What lies mostly past to is left out:
// that is the speech after the stretch, which stays as it was, and taking it
// again said "I can't feed my kids" twice. A loop that comes back, inside a
// call or across them, is cut down to its first line.
func redo(ctx context.Context, samples []float32, from, to time.Duration, decode decoder) (Transcription, error) {
	var out Transcription
	total := duration(len(samples))
	for start := from; to-start >= time.Second; start += window {
		end := min(start+window, total)
		if end-start < time.Second {
			break
		}
		tr, err := decode(ctx, samples[index(start):index(end)])
		if err != nil {
			return out, err
		}
		shift := start.Milliseconds()
		within := func(a, b int64) bool {
			from, end := ms(a+shift), ms(b+shift)
			return from < to && end-to < (end-from)/2
		}
		for _, s := range tr.Segments {
			if within(s.StartMs, s.EndMs) {
				s.StartMs, s.EndMs = s.StartMs+shift, s.EndMs+shift
				out.Segments = append(out.Segments, s)
			}
		}
		for _, w := range tr.Words {
			if within(w.StartMs, w.EndMs) {
				w.StartMs, w.EndMs = w.StartMs+shift, w.EndMs+shift
				out.Words = append(out.Words, w)
			}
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
