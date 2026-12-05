// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package cli

import (
	"path/filepath"
	"slices"
	"strings"
)

// Batch holds the flags every file-processing subcommand accepts. go-flags
// folds an embedded struct into the command's own option list, so these read
// as ordinary flags of each subcommand rather than as a group of their own.
//
// The letters are the platform's, shared with seek, media, fm and am: -f is
// force and nothing else, -n a dry run, -d the directory to write into. A
// letter that meant one thing here and another in the next tool of a pipeline
// would make every pipeline something to look up.
//
// --suffix and --ext are deliberately absent: their defaults differ per
// subcommand (recap appends "-recap", tr appends the target language, hear
// accepts media extensions rather than text ones), and a default that has to
// be patched after parsing is worse than a field declared where it belongs.
type Batch struct {
	Recursive bool   `short:"r" long:"recursive" description:"descend into subdirectories of directory arguments"`
	Output    string `short:"o" long:"output" value-name:"FILE" description:"write the result to this file instead of standard output"`
	OutputDir string `short:"d" long:"output-dir" value-name:"DIR" description:"write results below this directory, preserving the input layout"`
	FilesFrom string `long:"files-from" value-name:"LIST" description:"also process the files LIST names, one per line; - reads it from standard input"`
	Force     bool   `short:"f" long:"force" description:"redo the inputs whose output already exists"`
	DryRun    bool   `short:"n" long:"dry-run" description:"print the plan and exit without asking the model anything"`
	Quiet     bool   `short:"q" long:"quiet" description:"report nothing but errors"`
}

// Check reports the combinations that cannot both be honoured.
func (b Batch) Check() error {
	if b.Output != "" && b.OutputDir != "" {
		return Usagef("-o and -d are mutually exclusive")
	}
	return nil
}

// Format resolves --format: the flag when it is given, else the format the
// extension of -o names, else def. Writing "-o talk.json" and then having to
// add --format json is the kind of repetition that ends with the two
// disagreeing.
//
// formats is what the subcommand can produce; an -o extension outside it says
// nothing about the format and leaves def in place.
func Format(flag, out, def string, formats ...string) string {
	if flag != "" {
		return flag
	}
	name := strings.TrimPrefix(strings.ToLower(filepath.Ext(out)), ".")
	if name == "txt" {
		name = "text"
	}
	if name != "" && slices.Contains(formats, name) {
		return name
	}
	return def
}

// FormatExt is the file extension that goes with a --format value. Every
// format names its own extension; only "text" is spelled differently from the
// flag that asks for it.
func FormatExt(format string) string {
	if format == "text" {
		return ".txt"
	}
	return "." + format
}

// formatNames are the --format values of every subcommand. Before 0.7 -f was
// the format, so "ai hear -f srt" now reads as --force and a file called srt;
// knowing the names is what lets that be explained rather than reported as a
// missing file.
var formatNames = []string{"text", "txt", "json", "srt", "vtt", "md"}
