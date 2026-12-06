// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package search asks seek where something was said in a library.
//
// fm has no index of its own and loads no model: seek does both, and it
// answers a query a line on its standard input with a JSON line on its
// standard output. A Client keeps one such seek running beside the server,
// started by the first search, so that every search after it costs the search
// rather than the start: seek loads an embedding model, which takes seconds.
// After idle with no search it is stopped again, and the memory the model
// holds goes back to the machine.
package search

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Hit is one place a query was found, in library terms.
type Hit struct {
	Show    string        // the show's name, its directory
	Episode string        // the episode's base name
	At      time.Duration // the moment to play from
	Quote   string        // what is said there
}

// idle is how long seek is kept running with no search.
const idle = 10 * time.Minute

// timeout bounds one search, the start of seek included: loading the model
// is most of it.
const timeout = time.Minute

// Client searches a library through seek.
type Client struct {
	bin   string // the seek program
	lib   string // the library's root
	index string // the root of the index, where seek's paths start

	mu    sync.Mutex
	proc  *process // nil while seek is not running
	timer *time.Timer
}

// Open returns the client of the library at root, or the reason it cannot
// search: seek is not installed, or no index covers the library. An index
// covers it when it lives at root or above it, where seek itself looks.
func Open(root string) (*Client, error) {
	bin, err := exec.LookPath("seek")
	if err != nil {
		return nil, errors.New("seek is not installed")
	}
	lib, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	index, ok := findIndex(lib)
	if !ok {
		return nil, fmt.Errorf("no seek index at %s or above it: seek index -r makes one", lib)
	}
	return &Client{bin: bin, lib: lib, index: index}, nil
}

// findIndex walks up from dir to the directory holding .seek/index.db.
func findIndex(dir string) (string, bool) {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".seek", "index.db")); err == nil {
			return dir, true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// Find returns the places q was found, best first. A hit outside the library,
// or in a file that is not an episode of it, is left out.
func (c *Client) Find(ctx context.Context, q string) ([]Hit, error) {
	q = strings.Join(strings.Fields(q), " ") // one line, whatever was typed
	if q == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc == nil {
		p, err := start(c.bin, c.lib)
		if err != nil {
			return nil, err
		}
		c.proc = p
	}
	res, err := c.proc.ask(ctx, q)
	if err != nil {
		// A seek that failed, or did not answer in time, may still answer
		// this query later, out of step with the next one: it goes, and the
		// next search starts another.
		c.proc.stop()
		c.proc = nil
		return nil, err
	}
	c.stopLater()

	var hits []Hit
	for _, h := range res.Hits {
		if hit, ok := c.place(h); ok {
			hits = append(hits, hit)
		}
	}
	return hits, nil
}

// stopLater stops seek after idle with no search; each search starts the
// wait again. It is called with c.mu held.
func (c *Client) stopLater() {
	if c.timer != nil {
		c.timer.Stop()
	}
	p := c.proc
	c.timer = time.AfterFunc(idle, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.proc == p {
			c.proc.stop()
			c.proc = nil
		}
	})
}

// Close stops seek if it is running.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
	}
	if c.proc != nil {
		c.proc.stop()
		c.proc = nil
	}
}

// place turns seek's path, relative to the index, into a show and an
// episode: the library's root holds the shows, or is the one show.
func (c *Client) place(h hit) (Hit, bool) {
	abs := filepath.Join(c.index, filepath.FromSlash(h.Path))
	rel, err := filepath.Rel(c.lib, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return Hit{}, false
	}
	if !strings.EqualFold(filepath.Ext(rel), ".mp3") {
		return Hit{}, false // fm serves mp3 alone
	}
	dir, file := filepath.Split(rel)
	show := filepath.Clean(dir)
	switch {
	case dir == "":
		show = filepath.Base(c.lib)
	case strings.ContainsRune(show, filepath.Separator):
		return Hit{}, false // deeper than a show
	}
	return Hit{
		Show:    show,
		Episode: strings.TrimSuffix(file, filepath.Ext(file)),
		At:      time.Duration(h.AtMs) * time.Millisecond,
		Quote:   h.Quote,
	}, true
}

// result and hit are the part of seek's answer fm reads.
type result struct {
	Query string `json:"query"`
	Hits  []hit  `json:"hits"`
}

type hit struct {
	Path  string `json:"path"`
	AtMs  int64  `json:"at_ms"`
	Quote string `json:"quote"`
}

// process is one running seek find.
type process struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	lines  chan string // seek's answers, a line each
	stderr *tail
}

// start runs seek find on the library, reading queries from its standard
// input. -C starts seek's search for the index at the library, as Open's did.
func start(bin, lib string) (*process, error) {
	cmd := exec.Command(bin, "-C", lib, "find", "--format", "json", "-q")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// One line of room: an answer that comes after its search gave up on it
	// lands there, and the reader goes on to the end of the output rather
	// than waiting for someone to take it.
	p := &process{cmd: cmd, in: in, lines: make(chan string, 1), stderr: &tail{}}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting seek: %w", err)
	}
	go func() {
		defer close(p.lines)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for sc.Scan() {
			p.lines <- sc.Text()
		}
	}()
	return p, nil
}

// ask writes a query and reads its answer.
func (p *process) ask(ctx context.Context, q string) (result, error) {
	if _, err := io.WriteString(p.in, q+"\n"); err != nil {
		return result{}, p.failed(err)
	}
	select {
	case line, ok := <-p.lines:
		if !ok {
			return result{}, p.failed(io.ErrUnexpectedEOF)
		}
		var res result
		if err := json.Unmarshal([]byte(line), &res); err != nil {
			return result{}, fmt.Errorf("seek answered %q: %w", line, err)
		}
		return res, nil
	case <-ctx.Done():
		return result{}, fmt.Errorf("seek: %w", ctx.Err())
	}
}

// failed says why seek stopped answering: what it said last, when it said
// anything.
func (p *process) failed(err error) error {
	if msg := p.stderr.last(); msg != "" {
		return fmt.Errorf("seek: %s", msg)
	}
	return fmt.Errorf("seek: %w", err)
}

// stop ends seek: its input closes, which ends a seek that is waiting for a
// query, and one that is not is killed.
func (p *process) stop() {
	_ = p.in.Close()
	done := make(chan struct{})
	go func() {
		_ = p.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
	}
}

// tail keeps the end of what seek writes to its standard error.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if n := len(t.buf); n > 4096 {
		t.buf = t.buf[n-4096:]
	}
	return len(b), nil
}

// last is the last line written, without its newline.
func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(string(t.buf))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}
