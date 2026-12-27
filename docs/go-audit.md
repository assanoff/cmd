# go-audit

`go-audit` runs a set of checks over a Go module — go vet and the analyzers of
go fix, staticcheck, golangci-lint, exhaustruct, gosec, nilaway, deadcode,
govulncheck, go-licenses, gostyle, gopls check, `go mod tidy -diff` and gofmt —
and writes one report of them all. It changes nothing in the module. The reports go into
`~/.go-style` (`$GO_STYLE_HOME` if set), filed by module path, beside those of
the [go-style](https://github.com/assanoff/go-style-skills) Claude Code plugin:
they can be read from any directory, and no repository grows a directory of
reports.

```sh
go install github.com/assanoff/cmd/go-audit@latest

cd ~/code/payments
go-audit                                       # every check over ./...
go-audit -only vet,staticcheck ./internal/...  # some of them, over some packages
go-audit -skip govulncheck                     # offline
```

It prints a line per check — ok, found, skipped or error, the number of
findings, the time — and where the report is. The tools are not dependencies of
go-audit: a check whose program is missing is skipped, and its line says what
to `go install`. The exit status is 0 when nothing was found, 1 when something
was, and 2 when a check could not do its job, such as code that does not build.

[examples/go-audit](../examples/go-audit/) is a module with mistakes in it
to try the checks on.

## The scope of a report

Files, tests and changes in git narrow the report, its scope:

```sh
go-audit internal/store/store.go       # the findings in these files
go-audit -tests                        # and in the _test.go files
go-audit -staged                       # on the lines in the index
go-audit -unstaged                     # on the lines changed since, and in new files
go-audit -diff origin/master           # on the lines of the branch, committed or not
go-audit -staged -whole-files          # anywhere in the staged files
```

The checks still run over the packages, `./...` by default, since most tools
take nothing smaller and deadcode needs the whole program; the report keeps
the findings in scope and the line of each check counts the rest. The findings
in `_test.go` files are left out unless `-tests` takes them in or the files are
named: a report is about the code that ships by default. A scope with
no Go file in it exits 0 with no report, so `go-audit -staged` can sit in a
pre-commit hook.

## The config

The checks are YAML, built into the binary as
[go-audit.yml](../go-audit/go-audit.yml), beside
[golangci.yml](../go-audit/golangci.yml), the config of golangci-lint for its
checks. `go-audit config -init` copies both into the store, and a copy then
replaces the built-in file as a whole: a check can be turned off, changed or
added. A tool that prints the JSON of
`go vet -json`, `file:line: message` lines or a diff needs no code, only an
entry:

```yaml
checks:
  - name: nilaway
    cmd: [nilaway, -json, -pretty-print=false, "-include-pkgs={module}", "{packages}"]
    format: vet-json
    install: go.uber.org/nilaway/cmd/nilaway@latest
```

`go-audit config` shows the config in use and what the built-in one has that
yours lacks, so that the checks a newer go-audit brings are not lost silently.

exhaustruct, which wants every field of a struct literal set, checks only the
types marked `//exhaustruct:enforce` or named in golangci.yml: a config, say,
or a type a mapping fills in. For every type it would ask for the fields of
zero value that the Go style guides leave out.

## Reading the reports

The reports are Markdown for people and JSON for programs, and three commands
read them:

```sh
go-audit reports      # the ten newest of all modules; "." for this module's
go-audit show         # the newest of this module, as a page in the browser
go-audit web          # the whole store, on localhost:8781
```

`show` writes a page of HTML beside the report, with each `file:line` linked
into the editor the config names, or to the file without one. `web` serves the
store and reads it afresh for each page: a `file:line` there leads to a page of
the file, with the findings of the report under their lines and a warning if
the file changed since. It answers only on localhost and reads nothing outside
the store and the modules its reports name.

`go doc github.com/assanoff/cmd/go-audit@latest` has the rest: every format,
the substitutions a command may use, the layout of the store and the fields of
the JSON.
