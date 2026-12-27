# go-audit

`go-audit` runs a set of checks over a Go module — go vet and the analyzers of
go fix, staticcheck, golangci-lint, exhaustruct, gosec, nilaway, deadcode,
govulncheck, go-licenses, gostyle, gopls check, `go mod tidy -diff` and gofmt —
and writes one report of them all. It changes nothing in the module. The
reports go into `~/.go-style` (`$GO_STYLE_HOME` if set), filed by module path,
beside those of the [go-style](https://github.com/assanoff/go-style-skills)
Claude Code plugin: they can be read from any directory, and no repository
grows a directory of reports.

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

## Usage

```
go-audit [-c N] [-only a,b] [-skip a,b] [-tests]
         [-diff rev] [-staged] [-unstaged] [-whole-files] [packages | files]
go-audit reports [-n N] [filter]
go-audit show [-o file] [report]
go-audit web [-a addr] [-n]
go-audit config [-init]
go-audit version
```

## Running the checks

go-audit runs the checks over the packages, ./... of the current directory
by default, one after another, and prints a line for each: its status, the
number of findings, the time it took and a note. Then it writes the report
into the store and prints where the report and the output of the checks are:

```sh
go-audit
go-audit ./internal/...
go-audit -only vet,gopls
go-audit -skip gostyle -c 4
```

A check is ok when it found nothing, found when it found something, skipped
when its program, a file it needs or a Go new enough is missing, and error
when it could not do its job: the code does not build, the tool crashed or
its output does not read. A skipped check says what to install. The exit
status is 0 when nothing was found, 1 when something was, and 2 when a check
failed or go-audit was called wrongly.

`-only` runs the checks it names, those that are off as well; `-skip` leaves out
the checks it names. Ctrl-C stops the checks that run; no report is written
then.

`-c N` runs up to N checks at a time; the lines are printed in the order of the
config all the same. It gains little: each check loads and type-checks the
packages on its own, on all the cores, so the checks share the processor
while the memory they need adds up. With a cold build cache it loses, as the
checks build the same dependencies at once, while with `-c 1` the first check
fills the cache for the rest. The wall time and the peak memory of all the
processes, for the 14 checks the built-in config had in v0.1.0, over
`github.com/assanoff/cmd/ai` on 8 cores and Go 1.27.2:

```
cache   -c 1          -c 4           -c 10
warm    39s   2.5 GB  35s    3.0 GB  33s  3.3 GB
cold    2m7s  2.8 GB  3m59s  3.4 GB
```

The checks run in the module root, with packages relative to the current
directory made relative to it. A directory may go without ./ in front, as
internal/store or internal/..., when it is there; the go command would take
it for an import path. The checks do not change the module: go-audit writes
only into the store.

## The scope

Some flags and arguments narrow what the report has, its scope:

```sh
go-audit internal/store/store.go cmd/main.go   # these files
go-audit -tests                                # the _test.go files too
go-audit -staged                               # the lines in the index
go-audit -unstaged                             # the lines changed since, and new files
go-audit -staged -unstaged                     # all that is not committed
go-audit -diff origin/master                   # since the branch began, committed or not
go-audit -staged -whole-files ./internal/...   # all lines of the staged files there
```

Go files as arguments stand for the packages of their directories, and the
report keeps the findings in those files alone; as with the go command,
files and packages do not mix.

The report leaves out the findings in `_test.go` files, so that it is about
the code that ships, unless `-tests` takes them in or the files are named. It
says so in its scope, and the line of each check counts what it left out:
`12 in _test.go files, -tests shows them`. `-tests` goes with the flags of
changes too: the tests changed are in only with it.

`-staged` keeps the findings on the lines that changed in the index since
HEAD, and `-unstaged` those on the lines that changed in the working tree and
are not staged, as well as in the Go files git does not track yet; the two
together keep all that is not committed. `-diff rev` keeps the lines changed
since the commit where HEAD and rev part ways, committed or not, and the new
files: the work of a branch, with `-diff origin/master`. `-diff HEAD` is the
same as `-staged -unstaged`, and goes with neither. `-whole-files` keeps all
lines of the files that changed rather than only those that did. The lines
of the index are found where they are in the working tree, as the checks
read the files there; a staged line changed again since is no longer there
to report. Settings of git such as diff.noprefix change nothing here.

The checks run over the packages all the same, ./... by default, as most tools
take nothing smaller than a package, and some, such as deadcode, need the whole
program to be right. Only `{files}` narrows to the files in scope, so that
gofmt and gopls check read no more. To be quick over a large module, name the
packages too: go-audit `-staged` `./internal/`... A finding out of scope is
left out of the report and counted in the note of its check, `3 out of scope`;
a check whose findings are all out of it is ok. With files or changes in git,
the findings about no file in particular, such as a `go.mod` that is not tidy
or a license, are out of scope too. When the scope has no Go file at all,
go-audit says so and exits 0 with no report, so that go-audit `-staged` in a
hook of git lets a commit of other files through.

## The config

The checks are described in YAML. The built-in config is
[go-audit.yml](../go-audit/go-audit.yml); `go-audit config -init` puts a copy
of it into the store, beside `golangci.yml`, the config of golangci-lint for
its checks, built in as well. The `go-audit.yml` in the store then replaces the
built-in one as a whole, so that checks can be turned off, changed and added;
so does `golangci.yml`. `go-audit config` shows which file is in use, its
checks, and the checks of the built-in config that one's own lacks or describes
otherwise, so that what a newer go-audit brings is not lost silently. A check:

```yaml
checks:
  - name: nilaway
    cmd: [nilaway, -json, -pretty-print=false, "-include-pkgs={module}", "{packages}"]
    format: vet-json
    install: go.uber.org/nilaway/cmd/nilaway@latest
```

has a name, for `-only`, `-skip` and the files of its output; the command, run in
the module root; the format of its output; and optionally what to go install
when the command is missing, the oldest Go it works with (`go: 1.26`), a note
for the report and `off: true`, which leaves it out unless `-only` names it.
The command may use these substitutions:

```
{packages}          the packages go-audit was given, ./... by default
{files}             the Go files of those packages that are in scope
{module}            the module path
{gotooldir}         go env GOTOOLDIR in the module root: the tools of the
                    Go that GOTOOLCHAIN picks there
{bin:NAME}          the full path of the program NAME
{file:NAME}         the file NAME in the module root
{golangci-config}   --config=<store>/golangci.yml, or without it the built-in
                    one, written into the directory of the output
{project-golangci}  --config= and the golangci-lint config of the module
```

`{packages}` and `{files}` take an argument of their own each. A substitution
with no value, such as a program or a file that is not there, skips the check
with a note. A mistake in the config stops go-audit with the file and the line
of the check.

The formats tell go-audit how to read what a check prints. Three suit many
tools, so that a new check of such a tool needs no code:

```
vet-json  the JSON of go vet -json and of analyzers run with -json, such as
          nilaway: findings with the analyzer as the rule
lines     a finding per line, file:line[:col]: message as gopls check prints,
          or a file alone as gofmt -l does
diff      one finding when there is any output, as go mod tidy -diff prints
```

The others are those of one tool each:

```
staticcheck  staticcheck -f json; a package that does not build is an error
golangci     golangci-lint run --output.json.path=stdout, with the line of
             code golangci-lint gives; the typecheck linter is an error
gosec        gosec -fmt=json; a package gosec could not type-check is an
             error, as its issues are then only what the syntax shows; a
             gosec built with an older Go cannot read the packages at all
deadcode     deadcode -json: unreachable functions; with no main package
             and no test there is nothing to start from, and the check is
             skipped
govulncheck  govulncheck -format json: a finding for each vulnerability the
             code calls, at the line that calls it; those in code it only
             imports or requires are counted in the note
go-licenses  go-licenses check: a finding with no position for each library
             whose license is unknown or not allowed, the license as the
             rule; the warnings around them are left out
```

A check that exits non-zero and finds nothing failed, whatever its format;
vet-json also takes an error of an analyzer or a non-zero exit of go vet for a
failure, and lines anything on stderr with a non-zero exit.

The built-in config runs go vet and the analyzers of go fix, staticcheck,
golangci-lint twice, exhaustruct, gosec, nilaway, deadcode, govulncheck,
go-licenses, gostyle, gopls check, go mod tidy `-diff` and gofmt `-l`, in this
order; shadow and capslock are there, off. golangci-lint runs once with the
standard set, the same for every module, and once more as golangci-project
with the module's own config, if it has one. govulncheck needs the network:
offline, `-skip govulncheck`.

exhaustruct checks that a literal of a struct sets all its fields, but only
for the types marked `//exhaustruct:enforce`, or those the enforce-patterns of
`golangci.yml` name, a config, say, or a type a mapping fills in;
`//exhaustruct:optional` on a field lets it be left out.
Every type, as exhaustruct checks by default, would ask for the fields of
zero value that the Go style guides leave out. It runs within golangci-lint,
whose `golangci.yml` holds its settings, as its own build cannot read the
packages of Go 1.27 yet. A `golangci.yml` of one's own from before has none of
them, and exhaustruct then checks every type; `go-audit config` says when
that file differs from the built-in one.

## Listing reports

`go-audit reports` lists the reports in the store, newest first, ten of them
unless `-n` says otherwise; `-n 0` lists all. A filter keeps the reports of the
modules whose path contains it, and `.` keeps those of the module holding the
current directory:

```sh
go-audit reports
go-audit reports -n 0 payments
go-audit reports .
```

Each line gives the time of the report, the module, the kind and label of the
report, the number of findings and a one-line summary. A report whose JSON
twin is missing, unreadable or of an older format is listed all the same, with
the reason in place of the summary.

## Showing a report

`go-audit show` writes a report as a page of HTML beside it in the store and
opens the page in a web browser. With no argument it is the newest report of
the module holding the current directory, or outside a module the newest of
all. An argument is the path of a report, its `.md` or its `.json`; its name or
the start of it, such as its time; or a part of its module and name that
only one report has:

```sh
go-audit show
go-audit show 20261016-1749
go-audit show payments
go-audit show -o report.html
```

The `-o` flag writes the page there instead and opens no browser, for a page to
keep or to send; as in the go command, a directory takes the default name.

The page works for both kinds of report. A position in it, file:line[:col] in
code or in the text, links to the file when it is under the root of the
report: into the editor of the config, or to the file itself without one.
HTML in a report is shown as text, and so is a link anywhere but to the web,
to mail or within the page, as a report quotes what tools print about code.

Each section of the page folds, its heading opening and closing it, and the
arrow at the end of a heading leads up to the section it is in, or to the
top. A heading has the id GitHub gives it, so that #vet-1-finding leads to
the findings of vet; a link opens the section it leads to.

In the report of an audit, the table of the checks links to the findings of
each. The findings of a check that come under several rules, with more than
one under some, are in groups by rule, the rule with the most first, and a
table of the rules at the top of the check links to them. The start that the
messages of a list share goes above it once, as gostyle repeats the text of
its rule in each finding. The page of an audit is made from its `.json` twin,
so that an older report has the links and the groups as well.

## Browsing the store

`go-audit web` serves the store on localhost:8781, or the address `-a` gives, and
opens it in a web browser unless `-n` says not to; Ctrl-C stops it. It reads
the store afresh for each page, so a new report is there without a restart:

```
/                                     all the reports, newest first
/<module>/                            the reports of a module
/<module>/<report>                    a report, as go-audit show writes it
/src/<module>/<file>?report=<report>  a file of the module
```

A file:line of a report leads to the page of the file: its lines numbered,
the line of the finding marked, and the findings of the report in that file
under their lines, with what found them and the rule. A finding about the
whole file, or about a line the file no longer has, stands above the code.
The page warns when the file changed after the report, as its lines may
have moved, and links to the editor of the config if there is one.

The modules and their roots come from the reports alone, and the store and
the code are read each through its directory as a root (os.Root), so that a
page cannot reach a file outside them, not even through a symbolic link.
The server answers GET only, and only to requests for localhost, 127.0.0.1
or ::1, so that a web page elsewhere cannot read the store through a name
of its own that resolves to this machine.

## The store

The store is `$GO_STYLE_HOME`, or `.go``-style` in the home directory. It holds
plain files and no database:

```sh
go-audit.yml                                one's own config, if any
golangci.yml                                one's own config of golangci-lint, if any
reports/<module>/<time>-style-<label>.md    a go-style report, label = guides
reports/<module>/<time>-style-<label>.json
reports/<module>/<time>-audit.md            a go-audit report
reports/<module>/<time>-audit.json
reports/<module>/<time>-<kind>.html         the page of go-audit show
runs/<module>/<time>-audit/<check>.out      the stdout of a check
runs/<module>/<time>-audit/<check>.log      its stderr
runs/<module>/<time>-audit/golangci.yml     the built-in one, without one's own
```

`<module>` is the module path from `go.mod`, escaped as in the module cache:
each capital letter becomes `!` and the lower-case letter, so that Foo and foo
stay apart on a case-insensitive file system. Any path a main module may have
is taken, `myapp` as well as `github.com/BurntSushi/toml`; it is checked as
`golang.org/x/mod/module.CheckImportPath` checks an import path. `<time>` is
YYYYMMDD-HHMMSS in local time, first in the name, so that sorting by name is
sorting by time. A second report of a module in the same second gets -2 at
the end of its name, a third -3.

The `.md` file is the report for people. Its `.json` twin is for programs; the
list reads only these fields of it, which every kind of report has:

```
format   1, the version of these fields
kind     "style" or "audit"
module   the module path
root     the directory the module was in when it was checked
time     when the report was written, RFC 3339 with a UTC offset
label    the guides of a style report; the packages or files of an
         audit, and the flags of its scope
total    the number of findings (of a style report: the verified ones)
summary  one line for the list, such as "must 58 · should 336 · consider 65"
```

Everything else in the JSON belongs to its kind, so a new kind of report needs
no change to the list. That of an audit has the packages, the files named and
the flags of the scope, if any, the Go version, the config, `-c`, the wall time
and the directory of the output; checks, each with
its name, status, count, seconds, note and output files; and findings, each
with its check, file, line, col, rule, message and the line of code at the
time of the run.
