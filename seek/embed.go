// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// embedEnv names the command seek gets its vectors from. seek never loads a
// model itself: the models are ai's, and a tool reaches another only through
// a command the environment names.
const embedEnv = "SEEK_EMBED"

// defaultEmbed is the embedder when SEEK_EMBED is not set at all.
var defaultEmbed = []string{"ai", "embed"}

// embedCommand is the embedder's command line, split at blanks; there is no
// quoting. SEEK_EMBED set to nothing means no embedder: an index of words
// alone, and searches by words alone.
func embedCommand() []string {
	v, ok := os.LookupEnv(embedEnv)
	if !ok {
		return defaultEmbed
	}
	return strings.Fields(v)
}

// embedder is a running embedding command, kept for as many calls as there
// are, since loading the model is what costs.
//
// The contract is ai embed's: one line of text in, one JSON line out, in
// order, {"model": ..., "embedding": [...]}. seek adds -m with the model an
// index was built with, so the same model answers whatever the embed role
// says today; --query when the lines are queries; and -q when seek itself is
// quiet. Anything that keeps that contract can stand in for ai.
type embedder struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	name  string // how it is spelled in a message
	model string // the model that answered, from its first answer

	mu      sync.Mutex
	done    bool // the process has been waited for
	waitErr error
}

func startEmbedder(ctx context.Context, argv []string, model string, query, quiet bool) (*embedder, error) {
	if len(argv) == 0 {
		return nil, errors.New(embedEnv + " is empty")
	}
	args := append([]string(nil), argv[1:]...)
	if model != "" {
		args = append(args, "-m", model)
	}
	if query {
		args = append(args, "--query")
	}
	if quiet {
		args = append(args, "-q")
	}

	cmd := exec.CommandContext(ctx, argv[0], args...)
	cmd.Stderr = stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	name := strings.Join(argv, " ")
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &embedder{cmd: cmd, in: in, out: bufio.NewReader(out), name: name, model: model}, nil
}

// embed returns one vector per text, in order.
//
// The texts are written while the answers are read: written first and read
// after, a long batch would fill the pipe one way while the embedder waits on
// the other.
func (e *embedder) embed(texts []string) ([][]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	written := make(chan error, 1)
	go func() {
		w := bufio.NewWriter(e.in)
		for _, t := range texts {
			// One text is one line; a line break inside it would be two.
			t = strings.Join(strings.Fields(t), " ")
			if _, err := w.WriteString(t + "\n"); err != nil {
				written <- err
				return
			}
		}
		written <- w.Flush()
	}()

	vecs := make([][]float32, len(texts))
	for i := range texts {
		line, err := e.out.ReadBytes('\n')
		if err != nil {
			return nil, e.died(err)
		}
		var r struct {
			Model     string    `json:"model"`
			Embedding []float32 `json:"embedding"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("%s: answer %d: %w", e.name, i+1, err)
		}
		if len(r.Embedding) == 0 {
			return nil, fmt.Errorf("%s: no vector for %q", e.name, texts[i])
		}
		switch {
		case e.model == "":
			e.model = r.Model
		case r.Model != e.model:
			return nil, fmt.Errorf("%s answered with %s, not %s", e.name, r.Model, e.model)
		}
		vecs[i] = r.Embedding
	}
	if err := <-written; err != nil {
		return nil, e.died(err)
	}
	return vecs, nil
}

// died explains an embedder that stopped answering: by its exit status when
// it has one, which is what tells a missing model (ai exits 3) from a crash.
func (e *embedder) died(err error) error {
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", e.name, err)
	}
	if werr := e.wait(); werr != nil {
		return fmt.Errorf("%s stopped: %w", e.name, werr)
	}
	return fmt.Errorf("%s stopped answering", e.name)
}

// wait reaps the process, once.
func (e *embedder) wait() error {
	if !e.done {
		e.waitErr = e.cmd.Wait()
		e.done = true
	}
	return e.waitErr
}

// close ends the input, which is how the embedder knows to exit, and waits
// for it.
func (e *embedder) close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		return nil
	}
	_ = e.in.Close()
	if err := e.wait(); err != nil {
		return fmt.Errorf("%s: %w", e.name, err)
	}
	return nil
}
