# cmd

Commands.

Each directory is a standalone program with its own `go.mod`, so installing one
command never drags in another's dependencies.

| Command | What it does |
| ------- | ------------ |
| [ai](ai) | Transcribe, prompt, summarize, translate and search recordings with local models |
| [seek](seek) | Find where something was said in audio and video, by meaning and by words |
| [media](media) | Download sound and video, trim silence, square covers, join tracks with chapters, shrink videos |
| [fm](fm) | Make, publish and play podcasts from directories of audio |
| [go-audit](go-audit) | Run the Go linters and checkers over a module, keep and browse the reports |
| [dupes](dupes) | Find duplicate files and directories across disks; move the extra copies aside, never delete |
| [reqlog](reqlog) | An HTTP endpoint that answers every request and prints what came in |
| [prr](prr) | Read GitLab merge requests and GitHub pull requests locally, review them with an agent |
| [rel](rel) | Release a repository: suggest the next version, check the commit, tag it and push the tag |

## Install

```sh
go install github.com/assanoff/cmd/ai@latest
```

Every command documents itself: run it with `-h` for the flags, read its
`doc.go`, or `go doc github.com/assanoff/cmd/ai@latest` from anywhere. Go 1.27
or newer is required; `GOTOOLCHAIN=auto` fetches it for you.

One wrinkle on Windows: `ai` parses its flags with
[go-flags](https://github.com/jessevdk/go-flags), which there renders its own
help and errors in DOS style — `/model`, `/h` — while this README and every
`doc.go` use `--model` and `-h`. Both spellings parse, so nothing breaks and no
script has to change; only the generated help disagrees with the prose. The
`forceposix` build tag would align them, at the cost of an install command
nobody would guess and a `gup update` that silently drops it, which is a worse
trade than the mismatch.

## Platform

`ai` and `fm` began as one podcast pipeline. They are becoming a set of media
tools that applications are built from, in two layers:

```
apps    fm     podcasts             serve · gen · init · add
        am     notes and courses    add · serve
        ────────── contracts: files beside the media, formats, flags ──────────
tools   ai     models               hear · tr · recap · ask · embed · img · stack
        seek   the index            index · find · ls · rm · serve
        media  ffmpeg and yt-dlp    fetch · audio · cover · mix · trim · chapters · shrink
```

`am` and `ai img` are planned. `media` has `fetch`, `audio`, `trim`, `cover`,
`mix`, `chapters` and `shrink`. `ai seek`, which `seek` grew out of, is gone since ai 0.8.

**Tools** do one thing and do not know who called them. Subcommands share a
tool when they share state: the models, the index, the ffmpeg and yt-dlp
toolchain. Tools never import each other. One reaches another only through a
command named in the environment: `seek` gets its vectors from `$SEEK_EMBED`,
`ai embed` unless set, and without it searches by words alone.

**Apps** know a task and a folder layout, and compose the tools. A command
belongs in an app only if it adds what only that app knows. `fm serve` knows
shows, feeds and the GUIDs a phone subscribed to. Transcribing, indexing or
writing chapters into a file knows none of that, so each of those is a tool's
job. `fm` and `am` are separate programs and share nothing but the tools.
Kronk lives only in `ai` and SQLite only in `seek`; the apps link neither.

### Contracts

- Results sit beside the media under its base name: `talk.mp3` gets
  `talk.srt`, `talk.txt`, `talk.md`, `talk.jpg`, and in `fm` `talk.pl`.
- An index lives in `.seek/` at the root of the directory it covers. `seek
  find` looks for it upwards from the current directory, the way git finds
  `.git`.
- SRT carries timed text, JSON Lines carries records, Markdown carries notes,
  and chapters are `0:00:00 Title` lines.
- A pipe joins programs when the chain runs at most one model. Between two
  models the hand-off goes through files; otherwise both sit in memory at once.

### Flags

Flags follow POSIX utility syntax with GNU long names. A letter in this table
means the same thing in every tool and app:

| Flag | Meaning |
| ---- | ------- |
| `-h, --help` | help |
| `--version` | version |
| `-q, --quiet` | report errors only |
| `-n, --dry-run` | say what would be done, change nothing |
| `-f, --force` | do it again although the result is there |
| `-i, --in-place` | change the input itself instead of writing beside it |
| `-j, --jobs N` | work on N files at once |
| `-r, --recursive` | descend into directory arguments |
| `-o, --output FILE` | write the result to FILE |
| `-d, --output-dir DIR` | write the results below DIR |
| `-C DIR` | run as if started in DIR |
| `--files-from FILE` | read the input paths from FILE, `-` for standard input |
| `--format FMT` | output format; `-o` implies it from the extension |

The inputs are operands, not flags: files and directories as arguments, `-` for
standard input. A `--files-from` list has one path per line, relative to the
list's directory; `#` starts a comment and globs are expanded. Every command
that writes is idempotent: whatever is there and up to date is left alone.

Results go to standard output and progress to standard error. The exit status
is 0 on success, 1 on failure and 2 on a usage mistake; `ai` adds 3 for a model
stack that is not installed.

A command's own letters are its own but never one of the above. In `ai`, `-m`
is the model, `-l` the input's language and `-t` the output's.

Flags are parsed with the standard library's `flag`: it does not group `-rn`,
and flags come before the operands, as POSIX has it. `ai`, with seven
subcommands and dozens of flags, uses go-flags instead.

## ai

`ai` runs language and speech models locally through
[Kronk](https://github.com/ardanlabs/kronk) — llama.cpp for text and whisper.cpp
for speech. There is no server and no Python: the SDK downloads the native
libraries and model files on first use and runs inference in-process.

```
ai hear    transcribe speech to text
ai ask     run one prompt against a local language model
ai recap   summarize text, map-reduce over long input
ai tr      translate text
ai embed   turn lines of text into vectors
ai stack   install and maintain the local model stack
```

Each reads standard input and writes standard output when given no arguments,
so they compose:

```sh
ai hear lecture.mkv | ai tr -t en | ai recap -s brief
```

Times travel through the pipeline as subtitles. `ai hear` writes SubRip unless
`--format` says otherwise, `ai tr` translates the words of subtitles and leaves
the timings alone, and `ai recap` reads subtitles as timestamped prose — which
is what makes a chapter list say where each chapter starts:

```sh
ai hear lecture.mkv | ai recap -s brief,terms,chapters,facts,tips
```

Given file or directory arguments, or a list of files with `--files-from`, they
process those instead, loading the model once for the whole batch. Each result
goes beside its input, written whole or not at all; one that is already there
is skipped unless `-f` is given, and `-n` prints the plan.

```sh
ai hear -l en -r ~/podcasts           # every episode.srt beside its audio
ai hear --files-from radio/hear.list  # the episodes a list names
ai recap -s chapters -d notes talks/  # talks/x.srt -> notes/x-recap.md
```

On music whisper can fall into a loop, one line or `[Music]` to the end of
the recording, losing whatever was said meanwhile. `ai hear` decodes such a
stretch again half a minute at a time from a clean start, which brings back
the DJ between the songs. Whisper also jumps audio, on its way into a loop
and over the music bed of an ad: the audio it jumped goes along with the
loop, and twenty seconds or more with no words are decoded again the same
way. A music station then takes about as long as speech, half its length or
a little more; speech, which hardly loops or jumps, takes no longer.

Roles (`fast`, `smart`, `asr`, ...) map to concrete model names through
`~/.config/ai/config`, so nothing hard-codes a model.

`ai embed` turns lines into vectors, one JSON line each, and keeps the model
loaded for as long as its input is open; it is what [seek](#seek) runs as a
co-process to search recordings by meaning.

```sh
printf 'talked about taxes\n' | ai embed --query
```

```sh
ai stack install          # libraries plus every model a role names
ai stack status           # what is installed, what each role resolves to
ai stack doctor           # check the whole thing end to end
ai stack use smart X      # point a role at a different model
ai stack use smart:en Y   # a different one for output written in English
```

### Layout

One binary, one module, and the implementation under `internal/`:

```
ai/
  main.go                 the parser and the dispatch table
  internal/
    cli/                  exit codes, progress, the batch driver, input and output
    llm/                  the Kronk engine — every text model goes through it
    asr/                  the Bucky engine — every speech model does
    config/               ~/.config/ai/config and the role table
    chunk/  subs/  walk/  prompt/
    cmd/
      ask/  embed/  hear/  recap/  tr/  stack/
```

This was five commands in five modules before (`ai-ask`, `ai-hear`, `ai-sum`,
`ai-tr`, `ai-stack`), each carrying its own copy of the config reader, the
model loader and the directory walker. The copies had drifted — the same role
resolved to different models depending on which command you asked — and a Kronk
bump meant editing five `go.mod` files that all installed into the same
`~/.kronk`. Sharing one set of packages is what that was for:
`internal/llm` is the only place this program runs a text model, and
`internal/asr` the only place it runs a speech model.

If the old binaries are still on your `PATH` they will keep pulling the shared
`~/.kronk` bundle back to whatever SDK they were built against. `ai stack
doctor` names them; remove them.

### Keeping the Kronk version in step

Kronk, its yzma binding and llama.cpp are a tested set, so they move together.
With one module that is now one command:

```sh
cd ai && go get github.com/ardanlabs/kronk@vX.Y.Z && go mod tidy
```

`ai --version` prints the Kronk version the binary was built against, and
`ai stack update` brings the native libraries to match it.

## seek

`seek` finds where something was said in a tree of recordings, by meaning as
well as by words: "talked about taxes" finds the minute where taxes came up, in
whichever file and whichever language it was.

```sh
go install github.com/assanoff/cmd/seek@latest

cd ~/podcasts
ai hear -r .                          # transcripts, beside the audio
seek index -r                         # the index, in ./.seek
seek find talked about taxes          # 0:12:34  show/episode.mp3, best first
seek find --format json "про налоги"  # the same for a program
seek serve                            # the same over HTTP, for a page
```

It indexes the transcripts `ai hear` leaves beside the media and transcribes
nothing itself. The index lives in `.seek/` at the root of the tree it covers,
and `seek` finds it from anywhere below, as git finds `.git`. Running `index`
again does only what is new or changed.

Vectors come from the command in `$SEEK_EMBED`, `ai embed` unless set, kept
running for as long as there is text to embed; `seek` links no model and
`ai` no database. With `SEEK_EMBED=` the index holds words alone. SQLite,
sqlite-vec and FTS5 are modernc.org's CGo-free builds.

The answers are the same JSON however they are asked for — `find --format
json`, a query a line on `find`'s standard input for a program that keeps one
`seek` running, or `serve`, which answers `/find`, `/files` and `/transcript`
on localhost. That is the interface a page or a player is built on; `seek`
itself has none. `go doc github.com/assanoff/cmd/seek` has the shapes.

## media

`media` works on audio and video files with ffmpeg and leaves each result
beside its source. It knows files and nothing of what they are for; `fm`
makes podcasts of what it leaves.

```sh
go install github.com/assanoff/cmd/media@latest

media fetch -d ./tracks 'https://youtube.com/playlist?list=...'  # 007. Title.mp3 each
media fetch --video -l ru https://youtu.be/...         # the video, dubbed in Russian
media fetch --pl --cover https://youtu.be/...          # and Title.pl, Title.jpg beside it
media audio -r ~/courses                               # lecture.mp3 beside each video
media trim -d ./trimmed ./tracks                       # the silence off their starts
media cover --at 4:10 lecture.mkv                      # a square frame, lecture.jpg
media cover https://youtu.be/...                       # a square thumbnail, cover.jpg
media mix --title 'Late Set 12' ./tracks               # one file, its chapters and .pl
media chapters set.mp3 set.pl                          # a tracklist into the file
media shrink -i -r ~/courses                           # HEVC at 720p, originals to the trash
yt-dlp --get-description URL | media chapters set.mp3  # a video's description
```

`fetch` downloads through yt-dlp: the sound as MP3 at 44.1 kHz, which `mix`
joins without encoding again, or with `--video` an MP4 in H.264 and AAC. A
second run fetches only what is new, and everything after `--` goes to
yt-dlp. `--pl` and `--cover` write beside each file a `.pl` of its title,
description and chapters and a square cover from its picture; a playlist's
own go into `.playlist.pl` and `.playlist.jpg`.

What `fetch` downloads is yours to answer for. YouTube's terms allow a
download only where YouTube offers one or with permission, and copyright
decides what a copy may be used for: one served beyond your own devices is
being distributed. `media` gives yt-dlp no account cookies, so it downloads
as a signed-out browser would and no account is at stake; a site that sees
too much of it slows or stops the downloads from that address for a while.

`audio` and `trim` work on several files at once, half the machine's threads
by default (`-j`), and print the paths they write in the order of their
inputs. `trim` cuts only the silence that opens a file, by stream copy; `-i`
replaces the files, keeping the originals as `.bkp` and their dates. A cover
is scaled until its short side fits and its middle taken, never squashed.

`mix` joins tracks by stream copy when they share a format and times each
chapter by the frames before it, padding included, so a long set does not
drift; tracks that differ are encoded again. It names chapters from the
tags, or from `Artist - Track.mp3`, and writes them into the file and into a
`.pl` beside it.

`shrink` writes HEVC at up to 720p on the graphics chip where there is one
(Quick Sync, NVENC, VideoToolbox) and with libx265 where there is none: a
1080p H.264 lecture comes out at a twelfth of its size. `-i` puts the
originals into the trash, where they can be had back.

A chapter is any line that carries a time, leading or trailing, so a whole
video description will do; a `.pl` is read by its own stricter rule. The
audio is stream-copied and keeps its tags, its cover and its date. `fm` and
`media` read a `.pl` with the same code, one file copied into both modules,
and `make check` fails when the copies differ: `radio` and `chapters` once
read one tracklist two ways.

## fm

`fm` makes, publishes and plays podcasts from plain directories of audio. It
has no Go dependencies and loads no model, and serving needs nothing, not
even ffmpeg. The chapters inside the audio are [media](#media)'s to write, and
the transcripts it shows come from [ai](#ai) (`ai hear --files-from
radio/hear.list`).

```sh
go install github.com/assanoff/cmd/fm@latest

cd ~/Music/gta/radio
fm serve .              # feeds for the phone, pages for the browser
fm init .               # an fm.conf template in every show
fm gen .                # the feeds written to disk, to host without fm
fm add -d talks https://youtu.be/...                         # an episode, .pl and art
fm add -d sets -mix 'https://youtube.com/playlist?list=...'  # a playlist as one
```

A show is a directory — MP3 files, a `.pl` descriptor beside each one with
its title, description and chapters, a transcript, a cover — and the
library is a directory of shows. There is no database and nothing to
register. `fm serve` renders each feed when a client asks for it and keeps it
until a file of its show changes; the length of an episode comes from its MP3
headers, so a request costs a directory listing, and a client that has the
current feed gets "not modified".

`fm add` puts episodes into a show: a video under its title, with its
description, chapters and art beside it; a playlist as an episode for each
video, or with `-mix` as one, its tracks kept in `.tracks` and joined with a
chapter for each. Files from the disk are copied in or made into MP3s. The
downloading and the converting are [media](#media)'s, run as a program.
`fm add` prints the command that transcribes what it added, and `-hear` runs
it. What it downloads is yours to answer for, as [media](#media) says, and a
feed of it is best kept to your own devices.

The pages list the shows, play an episode with a player that keeps going
while you browse, jump between its chapters and follow its transcript along
with the audio. With `seek` installed and an index over the library
(`seek index -r` at its root), they also find where something was said:
the search box lists the places, and a click plays the episode from that
moment. The feed URLs are the ones `radio` served, and the episode GUIDs stay
the same, so subscriptions made to it carry on without a single episode
downloaded twice.

Every command that writes is idempotent: what is there and up to date is
left alone, `-f` does it anyway and `-n` says what would be done. Flags go
before the operands. `fm -h` and
`go doc github.com/assanoff/cmd/fm@latest` have the rest.

It replaces `radio` and `chapters`, which wrote the same tracklist into a
feed and into the audio with two parsers that read it differently; their
last releases still install. `fm chapters` moved to `media chapters` in fm
0.7.

## go-audit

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

The checks are YAML, built into the binary as
[go-audit.yml](go-audit/go-audit.yml), beside
[golangci.yml](go-audit/golangci.yml), the config of golangci-lint for its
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

## dupes

`dupes` finds duplicate files and whole duplicate directories across disks
and reports them. It deletes nothing. A scan records the files in a SQLite
database (`~/.local/share/dupes/dupes.db`, or `-db`), and the other commands
report from it, as often and as narrowly as needed:

```sh
go install github.com/assanoff/cmd/dupes@latest

dupes scan D:\ E:\Backup               # record, then hash what may be copies
dupes files                            # top 10 groups by space to reclaim
dupes files -n 100 -ext mp4,mkv -min 1G
dupes dirs                             # directories holding the same files
dupes dirs -by name -similar 0.9       # same-named ones that nearly do
dupes files -n 0 -o dupes.csv          # everything, as CSV; .json for JSON
dupes stats
dupes web                              # the same reports in a browser
dupes forget E:/                       # drop a disk from the database
dupes reset                            # delete the database, start over

dupes mark E:\old                      # mark what in E:\old has a copy elsewhere
dupes apply -dry-run                   # what would move, and what not and why
dupes apply                            # move it into E:\.dupes-trash
dupes history                          # what was moved; restore moves it back
dupes web -rw                          # mark and move in the browser
```

A scan reads as little as it can: a file whose size is unique is never
opened, files of a shared size have their ends hashed first, and only those
whose ends match too are hashed whole. Scanning a path again reads only what
changed. Cleaning up never deletes: `apply` moves each marked file into
`.dupes-trash` on its own disk, after reading it and the copy that stays
again, and `restore` moves it back. Files compare `-by hash`, `name` or
`namesize`; directories `-by content` — the same files below them, whatever
the names inside — or `-by name`, the same-named pairs that share most of what
they hold. Subcommands are
[google/subcommands](https://github.com/google/subcommands); SQLite is
modernc.org's CGo-free build. `go doc github.com/assanoff/cmd/dupes@latest`
has the rest.

## reqlog

`reqlog` stands in for a service an integration sends to: it answers every
request the same way and prints what came in — method, path, headers and the
body, with JSON indented. Point the sender's host at it and keep the path.

```sh
go install github.com/assanoff/cmd/reqlog@latest

reqlog                              # http://127.0.0.1:8099, answers 200 {"ok":true}
reqlog -o sent.jsonl                # also append every request as a JSON line
reqlog -s 500                       # answer with an error to see the retries
reqlog -a :9000 -b OK               # another port, a plain-text answer
```

It listens on the loopback interface unless `-a` says otherwise. The `-o` file
keeps each body exactly as sent, byte order mark included; `go doc
github.com/assanoff/cmd/reqlog@latest` shows how to read it with jq.

## prr

`prr` reads and reviews other people's GitLab merge requests and GitHub pull
requests on the local machine. It works in bare clones of its own under
`~/prr`, so it never fetches into the repositories you work in.

```sh
go install github.com/assanoff/cmd/prr@latest
go install rsc.io/cmd/review@latest   # prr review hands the request to it
prr skill -install                    # the skill for Claude Code, see below
```

It reaches GitLab through [glab](https://gitlab.com/gitlab-org/cli) and GitHub
through [gh](https://cli.github.com), logged in to the hosts you use
(`glab auth login --hostname git.example.com`, `gh auth login`); public pull
requests on github.com are read without a login.

```sh
prr read https://gitlab.example.com/g/docs/-/merge_requests/77 \
         https://gitlab.example.com/g/docs/-/merge_requests/78  # rendered, side by side
prr review https://github.com/owner/repo/pull/12                # in review, one change
prr wait                                                        # until a thread wants the agent
prr post                                                        # what would go to the author
prr post -y                                                     # as a draft review on the host
```

`read` lays the files of the requests over their target branch and serves the
Markdown rendered, with the changed files on the side. `review` gives
[review](https://github.com/rsc/cmd/tree/main/review) a worktree holding one
commit, the whole request on its merge base, so every push of the author is a
new snapshot of one change, and brings in the discussions already on the host,
moved to the lines they are about in the current head. A comment with `@c` is
for the agent, which `prr wait` wakes up to answer it in its thread; a comment
without it is for people, and `prr post` sends those as remarks and replies to
the discussions: draft notes on GitLab or a pending review on GitHub, for you
to submit.

### The skill

The agent learns the loop from a skill built into the binary.
`prr skill -install` writes it to `~/.claude/skills/prr/SKILL.md`, and
`prr skill` prints it, for an agent that reads skills from elsewhere. Run
`prr skill -install` again after updating prr, so that the skill matches the
binary.

Then, in Claude Code, hand it the links and say what you want:

- "read these locally: <links>": it starts `prr read` and gives you the page;
- "review !77 with me": it starts `prr review`, then waits in the background
  for your `@c` comments and answers them in their threads, having looked at
  the code and the other threads first;
- "go through it first": it leaves its findings as threads of its own;
- "send my comments": it shows what `prr post` would send and posts the draft
  review only after your yes; you submit it on the host.

## Versioning

Every command carries its own semver line, because they are released
independently: a fix in `fm` should not spend a version of `ai`. This is a
multi-module repository, so the tags carry the module directory as a prefix —
the only form `go install github.com/assanoff/cmd/fm@v0.1.0` can resolve:

```sh
git tag fm/v0.1.0
```

[`rel`](rel) does the tagging, and checks the version before it does; what it
verifies is in [`.rel.yaml`](.rel.yaml). Each command reports the version it was
built from through `-version` (`go-audit version`), read out of the build info
Go stamps into a binary installed from a tag.

```sh
rel version                         # what every command is at
rel --module fm changes          # commits touching fm since its last tag
rel --module fm next             # the version those commits call for
rel --module fm auto             # tag that version and push it
rel --module fm patch            # the next patch, whatever the commits say
rel --module fm release v0.2.0
```

A release only goes out if the working tree is clean, the commit is on the
branch of the remote, the version is exactly one patch, minor, or major step
above that command's latest tag, something in that directory actually changed
since it (`--force` overrides), and the module builds and tests. `rel next` reads
the conventional commits — `feat:` is a minor step, a `!` marker or `BREAKING
CHANGE` is major, anything else a patch — and below v1 a breaking change becomes
a minor step instead. When there are only `chore`, `docs`, `test`, `ci` and
`style` commits, it calls for no release.

Going to v2 needs the module path to end in `/v2` first; `rel major` says so
rather than cutting a tag Go cannot resolve.

The development targets of the `Makefile` take a `MOD=` selector and run over
every command without it. `make check` is the gate: `fmt-check`, `pl-check`, `vet`,
`lint`, `test`.

```sh
make check              # all commands
make test MOD=fm     # just this one
make help               # the rest
```

`make eval SEEK_EVAL=~/Music/gta/radio` measures `seek`'s search on a real
archive: the queries of `seek/testdata/eval.txt`, each with what a passage
answering it says, against an index of that archive. It is what a change to
the search is judged by, so it runs before and after one, and no gate runs it.
