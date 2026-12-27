// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
go-audit runs the checks of its config, go vet, nilaway, gopls and others,
over a Go module and keeps the reports in one place in the home directory:
its own and those of the go-style Claude Code plugin.

Usage:

	go-audit [-c N] [-only a,b] [-skip a,b] [-tests]
	         [-diff rev] [-staged] [-unstaged] [-whole-files] [packages | files]
	go-audit reports [-n N] [filter]
	go-audit show [-o file] [report]
	go-audit web [-a addr] [-n]
	go-audit config [-init]
	go-audit version

For a start:

	go-audit                          # every check over ./...
	go-audit -only vet,staticcheck    # some of them
	go-audit -staged                  # the findings on the lines in the index
	go-audit show                     # the newest report, in a browser

The documentation is the page of go-audit in the repository: the checks, the
scope of a report, the config with its formats and substitutions, the
reports and the layout of the store. A directory that runs as it is lives in
examples/go-audit.

	https://github.com/assanoff/cmd/blob/master/docs/go-audit.md
*/
package main
