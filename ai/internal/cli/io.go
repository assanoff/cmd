// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// DescribeInput names an input for a progress line.
func DescribeInput(in string) string {
	if in == "-" {
		return "standard input"
	}
	return in
}

// ReadText reads a whole input, where "-" is standard input.
func ReadText(in string) (string, error) {
	if in == "-" {
		b, err := io.ReadAll(os.Stdin)
		return string(b), err
	}
	b, err := os.ReadFile(in)
	return string(b), err
}

// OpenInput returns a reader over an input, where "-" is standard input. It is
// for the commands that stream rather than read the whole thing: a two-hour
// recording does not belong in memory.
func OpenInput(in string) (io.Reader, func(), error) {
	if in == "-" {
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(in)
	if err != nil {
		return nil, nil, err
	}
	// The close error on a file opened only for reading says nothing a caller
	// could act on, and the result was already produced.
	return f, func() { _ = f.Close() }, nil
}

// WriteOutput runs write against the destination out, where an empty out is
// standard output.
//
// A file appears whole or not at all. write goes to a temporary file beside
// out, which is renamed over it only once write has succeeded; a failure or
// an interrupt removes it instead. The skip-what-exists rule depends on this:
// a half-written transcript left by Ctrl-C would otherwise count as done, and
// the next run would skip it for good.
func WriteOutput(out string, write func(io.Writer) error) error {
	if out == "" {
		return write(os.Stdout)
	}

	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Hidden, and ending in .tmp, so that no directory walk with an --ext
	// list takes a leftover for an input; one is left only by a kill -9.
	f, err := os.CreateTemp(dir, "."+filepath.Base(out)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()

	err = write(f)
	if err == nil {
		// CreateTemp makes the file private to its owner; the result is an
		// ordinary file, readable by whatever serves it.
		err = f.Chmod(0o644)
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(tmp, out)
	}
	if err != nil {
		// The error worth reporting is the one above; a temporary file that
		// cannot be removed is a lesser thing.
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// skipExisting honours the default of leaving finished work alone, so
// re-running a batch after an interruption only does what is left.
func skipExisting(out string, force bool, p *Printer, in string) (bool, error) {
	if out == "" || force {
		return false, nil
	}
	switch _, err := os.Stat(out); {
	case err == nil:
		p.Printf("skip %s: %s exists (-f redoes it)", in, out)
		return true, nil
	case os.IsNotExist(err):
		return false, nil
	default:
		return false, err
	}
}
