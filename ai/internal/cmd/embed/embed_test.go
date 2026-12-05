// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package embed

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// fake embeds each text as a vector of its length, and counts the calls.
type fake struct{ calls [][]string }

func (f *fake) embed(_ context.Context, texts []string) ([][]float32, error) {
	f.calls = append(f.calls, texts)
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = []float32{float32(len(t))}
	}
	return out, nil
}

func run(t *testing.T, input string) ([]record, *fake) {
	t.Helper()

	f := &fake{}
	var buf bytes.Buffer
	s := session{model: "m", embed: f.embed, w: bufio.NewWriter(&buf)}
	s.enc = json.NewEncoder(s.w)
	if err := s.stream(t.Context(), strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}

	var recs []record
	dec := json.NewDecoder(&buf)
	for {
		var r record
		if err := dec.Decode(&r); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	return recs, f
}

// One answer per line, in order, blank lines included: a caller matches
// answers to lines by counting.
func TestOneAnswerPerLine(t *testing.T) {
	recs, f := run(t, "ab\r\n\nabcd\nlast line without newline")

	want := []int{2, -1, 4, 25}
	if len(recs) != len(want) {
		t.Fatalf("got %d answers, want %d", len(recs), len(want))
	}
	for i, r := range recs {
		if r.Model != "m" {
			t.Errorf("answer %d names model %q, want m", i, r.Model)
		}
		switch {
		case want[i] < 0 && len(r.Embedding) != 0:
			t.Errorf("answer %d = %v, want empty for a blank line", i, r.Embedding)
		case want[i] >= 0 && (len(r.Embedding) != 1 || int(r.Embedding[0]) != want[i]):
			t.Errorf("answer %d = %v, want [%d]", i, r.Embedding, want[i])
		}
	}
	for _, call := range f.calls {
		for _, text := range call {
			if strings.TrimSpace(text) == "" {
				t.Error("a blank line went to the model")
			}
		}
	}
}

// A long input goes to the model in batches, not a call per line and not all
// at once.
func TestBatches(t *testing.T) {
	lines := strings.Repeat("passage\n", 3*batchSize)
	recs, f := run(t, lines)

	if len(recs) != 3*batchSize {
		t.Fatalf("got %d answers, want %d", len(recs), 3*batchSize)
	}
	for _, call := range f.calls {
		if len(call) > batchSize {
			t.Errorf("a call of %d texts, want at most %d", len(call), batchSize)
		}
	}
}

// A caller that writes one line and waits must get its answer without
// writing another.
func TestAnswersWithoutWaitingForMore(t *testing.T) {
	pr, pw := io.Pipe()
	out, ow := io.Pipe()

	f := &fake{}
	s := session{model: "m", embed: f.embed, w: bufio.NewWriter(ow)}
	s.enc = json.NewEncoder(s.w)
	done := make(chan error, 1)
	go func() { done <- s.stream(t.Context(), pr) }()

	if _, err := io.WriteString(pw, "query\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var r record
	if err := json.Unmarshal([]byte(line), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Embedding) != 1 || r.Embedding[0] != 5 {
		t.Errorf("answer = %v, want [5]", r.Embedding)
	}

	_ = pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// An interrupt stops a stream that is waiting for a line that never comes.
func TestInterruptWhileWaiting(t *testing.T) {
	pr, _ := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())

	f := &fake{}
	s := session{model: "m", embed: f.embed, w: bufio.NewWriter(io.Discard)}
	s.enc = json.NewEncoder(s.w)
	done := make(chan error, 1)
	go func() { done <- s.stream(ctx, pr) }()

	cancel()
	if err := <-done; err == nil {
		t.Error("an interrupted stream returned no error")
	}
}
