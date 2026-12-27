# seek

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

`seek ls` lists the indexed files and `seek rm` drops some from the index.
`seek <command> -h` prints a command's options.

## The index

It indexes the transcripts `ai hear` leaves beside the media and transcribes
nothing itself. The index lives in `.seek/` at the root of the tree it covers,
and `seek` finds it from anywhere below, as git finds `.git`. Running `index`
again does only what is new or changed.

## Vectors

Vectors come from the command in `$SEEK_EMBED`, `ai embed` unless set, kept
running for as long as there is text to embed; `seek` links no model and
`ai` no database. With `SEEK_EMBED=` the index holds words alone. SQLite,
sqlite-vec and FTS5 are modernc.org's CGo-free builds.

## For programs

The answers are the same JSON however they are asked for — `find --format
json`, a query a line on `find`'s standard input for a program that keeps one
`seek` running, or `serve`, which answers `/find`, `/files` and `/transcript`
on localhost. That is the interface a page or a player is built on; `seek`
itself has none. `go doc github.com/assanoff/cmd/seek` has the shapes.

[fm](fm.md) builds its search box on it, and
[examples/transcripts](../examples/transcripts/) indexes a recording and
searches it.
