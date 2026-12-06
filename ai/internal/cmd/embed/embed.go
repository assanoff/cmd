// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package embed turns lines of text into vectors.
package embed

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/assanoff/cmd/ai/internal/cli"
	"github.com/assanoff/cmd/ai/internal/config"
	"github.com/assanoff/cmd/ai/internal/llm"
)

// Name is how this subcommand labels its own progress.
const Name = "ai embed"

const (
	Short = "Turn lines of text into vectors"
	Long  = `Embeds text with the model of the embed role: one line in, one JSON line
out, in the same order.

    {"model":"<the model>","embedding":[0.0123,-0.0456,...]}

With no file arguments embed reads standard input. A line is answered as soon
as it has been read, and the model stays loaded until the input ends, so a
program that needs vectors can keep one embed running beside it and write to
it a line at a time rather than pay the load for every query. Lines that are
already waiting go to the model together, which is what makes a file of
passages quick.

A blank line gets an empty embedding, so the answers stay in step with the
lines. Every answer names its model, because vectors from two models cannot be
compared: whatever stores them has to know which model made them.

--query embeds search queries rather than passages. The models this is used
with are trained to put a query near the passage that answers it, not near
passages worded like it, and they have to be told which of the two a text is.`
)

// batchSize is the most lines that go to the model in one call. One call per
// line pays the per-call overhead hundreds of times over a long transcript; a
// whole transcript in one call is more than the context window may hold.
const batchSize = 16

// Command is the subcommand's flags.
type Command struct {
	ctx context.Context

	Model  string `short:"m" long:"model" value-name:"NAME" description:"the embed role, or an explicit provider/modelID"`
	Query  bool   `long:"query" description:"the lines are search queries, not passages"`
	Output string `short:"o" long:"output" value-name:"FILE" description:"write the vectors to this file instead of standard output"`
	Quiet  bool   `short:"q" long:"quiet" description:"report nothing but errors"`

	Args struct {
		Files []string `positional-arg-name:"file" description:"files of lines; none, or -, reads standard input"`
	} `positional-args:"yes"`
}

// New returns the subcommand bound to the run's context.
func New(ctx context.Context) *Command { return &Command{ctx: ctx} }

// Execute is the go-flags entry point.
func (c *Command) Execute([]string) error {
	files := c.Args.Files
	if len(files) == 0 {
		files = []string{"-"}
	}
	// A mistyped name should fail in a moment, not after the model has loaded.
	for _, f := range files {
		if f == "-" {
			continue
		}
		if _, err := os.Stat(f); err != nil {
			return err
		}
	}

	p := cli.NewPrinter(Name, c.Quiet)
	model := config.Resolve(c.Model, config.RoleEmbed)

	eng, err := llm.NewEmbedder(c.ctx, model, p.Logger(), p)
	if err != nil {
		return err
	}
	defer eng.Close()

	s := session{model: model, embed: eng.EmbedDocs}
	if c.Query {
		s.embed = eng.EmbedQueries
	}

	return cli.WriteOutput(c.Output, func(w io.Writer) error {
		s.w = bufio.NewWriter(w)
		s.enc = json.NewEncoder(s.w)
		for _, f := range files {
			if err := c.each(&s, f); err != nil {
				return err
			}
		}
		return s.w.Flush()
	})
}

// each embeds the lines of one input.
func (c *Command) each(s *session, in string) error {
	r, closeIn, err := cli.OpenInput(in)
	if err != nil {
		return err
	}
	defer closeIn()
	return s.stream(c.ctx, r)
}

// record is one line of output. The field names are what other programs
// parse, so they must not drift.
type record struct {
	Model     string    `json:"model"`
	Embedding []float32 `json:"embedding"`
}

// session is one run's model and destination.
type session struct {
	model string
	embed func(context.Context, []string) ([][]float32, error)
	w     *bufio.Writer
	enc   *json.Encoder
}

// line is one line read, or the end of the input in err.
type line struct {
	text string
	err  error
}

// stream embeds the lines of r, answering each batch as soon as it is read.
//
// The reading happens on its own goroutine so that an interrupt is not stuck
// behind a read: a terminal or an idle caller may never send another line.
func (s *session) stream(ctx context.Context, r io.Reader) error {
	lines := make(chan line, batchSize)
	go read(r, lines)

	for {
		batch, err := next(ctx, lines)
		if len(batch) > 0 {
			if aerr := s.answer(ctx, batch); aerr != nil {
				return aerr
			}
		}
		switch {
		case err == io.EOF:
			return nil
		case err != nil:
			return err
		}
	}
}

// read sends every line of r, then the error that ended it.
func read(r io.Reader, out chan<- line) {
	br := bufio.NewReader(r)
	for {
		s, err := br.ReadString('\n')
		// The last line of a file need not end in a newline.
		if s != "" || err == nil {
			out <- line{text: strings.TrimRight(s, "\r\n")}
		}
		if err != nil {
			out <- line{err: err}
			return
		}
	}
}

// next waits for one line and then takes the lines already waiting, up to
// batchSize. It never waits for a second line: a caller that writes one
// query and waits for its answer has to get it.
func next(ctx context.Context, lines <-chan line) ([]string, error) {
	var batch []string
	for len(batch) < batchSize {
		var l line
		if len(batch) == 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case l = <-lines:
			}
		} else {
			select {
			case l = <-lines:
			default:
				return batch, nil
			}
		}
		if l.err != nil {
			return batch, l.err
		}
		batch = append(batch, l.text)
	}
	return batch, nil
}

// answer embeds a batch and writes one record per line, then flushes, so the
// caller on the other end of a pipe has its answer now rather than when a
// buffer fills.
func (s *session) answer(ctx context.Context, batch []string) error {
	var (
		texts []string
		at    []int
	)
	for i, t := range batch {
		if strings.TrimSpace(t) != "" {
			texts = append(texts, t)
			at = append(at, i)
		}
	}

	vecs := make([][]float32, len(batch))
	if len(texts) > 0 {
		got, err := s.embed(ctx, texts)
		if err != nil {
			return err
		}
		for k, i := range at {
			vecs[i] = got[k]
		}
	}

	for _, v := range vecs {
		// Never null: an empty line's answer is an empty list.
		if v == nil {
			v = []float32{}
		}
		if err := s.enc.Encode(record{Model: s.model, Embedding: v}); err != nil {
			return err
		}
	}
	return s.w.Flush()
}
