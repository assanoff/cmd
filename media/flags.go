// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
)

// flags is a command's flag set with the platform's spelling: a common flag
// has a letter and a long name, -f and --force, and the help lists the two on
// one line. The standard library's flag package parses them; it reads -force
// and --force alike, and that is all a long name needs.
//
// It does not group letters (-rf is not -r -f), and it stops at the first
// operand, as POSIX has it. A flag written after an operand is reported as a
// mistake rather than taken for a path.
type flags struct {
	fs   *flag.FlagSet
	opts []option

	// passthrough makes a "--" after the operands the start of arguments for
	// another program, which parse leaves in rest: "media fetch URL --
	// --playlist-items 1-3" hands the last two to yt-dlp.
	passthrough bool
	rest        []string
}

// option is one line of help.
type option struct {
	short, long string
	value       string // the placeholder after the name, "" for a switch
	usage       string
	def         string // shown as "(default ...)" when not ""
}

func newFlags(name string) *flags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return &flags{fs: fs}
}

func (f *flags) names(o option, set func(name string)) {
	for _, n := range []string{o.short, o.long} {
		if n != "" {
			set(n)
		}
	}
	f.opts = append(f.opts, o)
}

func (f *flags) boolVar(p *bool, short, long, usage string) {
	f.names(option{short: short, long: long, usage: usage}, func(n string) {
		f.fs.BoolVar(p, n, false, usage)
	})
}

func (f *flags) stringVar(p *string, short, long, value, def, usage string) {
	*p = def
	f.names(option{short: short, long: long, value: value, usage: usage, def: def}, func(n string) {
		f.fs.StringVar(p, n, def, usage)
	})
}

func (f *flags) intVar(p *int, short, long, value string, def int, usage string) {
	*p = def
	o := option{short: short, long: long, value: value, usage: usage, def: strconv.Itoa(def)}
	f.names(o, func(n string) {
		f.fs.IntVar(p, n, def, usage)
	})
}

func (f *flags) floatVar(p *float64, short, long, value string, def float64, usage string) {
	*p = def
	def10 := strconv.FormatFloat(def, 'g', -1, 64)
	o := option{short: short, long: long, value: value, usage: usage, def: def10}
	f.names(o, func(n string) {
		f.fs.Float64Var(p, n, def, usage)
	})
}

func (f *flags) any() bool { return len(f.opts) > 0 }

// parse reads args and returns the operands.
func (f *flags) parse(args []string) ([]string, error) {
	if err := f.fs.Parse(args); err != nil {
		return nil, err
	}
	operands := f.fs.Args()

	// After "--" anything goes: that is how a file whose name starts with a
	// dash is named.
	if n := len(args) - len(operands); n > 0 && args[n-1] == "--" {
		return operands, nil
	}
	if i := slices.Index(operands, "--"); f.passthrough && i >= 0 {
		operands, f.rest = operands[:i], operands[i+1:]
	}
	for _, a := range operands {
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			return nil, fmt.Errorf("%s comes after an operand; flags go first", a)
		}
	}
	return operands, nil
}

func (f *flags) print(w io.Writer) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, o := range f.opts {
		var name string
		switch {
		case o.short != "" && o.long != "":
			name = "-" + o.short + ", --" + o.long
		case o.short != "":
			name = "-" + o.short
		default:
			name = "    --" + o.long
		}
		if o.value != "" {
			name += " " + o.value
		}
		usage := o.usage
		if o.def != "" {
			usage += " (default " + o.def + ")"
		}
		_, _ = fmt.Fprintf(tw, "  %s\t%s\n", name, usage)
	}
	_ = tw.Flush()
}
