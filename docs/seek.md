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

## Usage

```
seek [-C dir] <command> [options] [arguments]
```

```
index   index the transcripts beside media files
find    find where something was said
ls      list the indexed files
rm      drop files from the index
serve   answer searches over HTTP, as JSON
```

## The index

An index covers a tree and lives at its root, in `.seek/index.db`. Every
command but index finds it the way git finds `.git`: in the current directory
or the nearest one above it; `-C` starts from another directory. index makes
one in the current directory when there is none. Paths in the index are
relative to the root, so the tree can be moved with its index.

index takes the transcript `ai hear` left beside each media file — `talk.srt`, or
`talk.vtt`, beside `talk.mp3` — and transcribes nothing itself: a file with no
transcript is counted and left out, and `ai hear` is what makes one. A
directory contributes the files directly inside it whose extension is in
`--ext`; `-r` descends. A file whose transcript is unchanged since it was indexed
is skipped, so indexing a growing tree again costs only what is new; `-f`
indexes it anyway, and `-n` says what would be done.

Each transcript is cut into minute-long overlapping passages, and those into
pieces of ten seconds. A passage is stored with its words, in an FTS5 table,
and with a vector, in a sqlite-vec one; so is a piece. Both are the CGo-free
builds from `modernc.org`.

## Vectors

seek loads no model, and ai links no database. It runs the command `SEEK_EMBED`
names, `ai embed` when it is not set, and keeps it running for as long as it
has text to embed: lines in, one JSON line out each, `{"model": ...,
"embedding": [...]}`. To that command seek adds `-m` and the model an index was
built with, so that model answers whatever ai's embed role says today;
`--query` when the lines are search queries; and `-q` when seek is quiet.
Anything that keeps that contract can stand in for ai.

With `SEEK_EMBED` set to nothing, a new index holds words alone and is searched
by words alone. An index cannot change its kind afterwards, nor its model:
remove `.seek` and index again.

## Searching

find embeds the query and merges the passages nearest to it with those that
share its words: the vector finds what was meant, the words find the names
and terms. Only the passages close to the best one are listed: when the two
agree on some passage, those both found at a rank near its own; when they
agree on none, those about as near the query. The answer for each passage is
the moment of the piece in it nearest the query, not the start of its
minute. If the embedder cannot be run, find says so and searches by words.

Given no query, find reads queries from standard input, one a line, and
answers each with one JSON line as soon as it is read. That is how a program
keeps one seek beside it and searches without starting it for every query.

## The API

The answers are JSON in the same shapes whichever way they are asked for:
find `--format json`, a query on find's standard input, or serve over HTTP.

```
result   {"query", "hits": [hit]}
hit      {"path", "title", "at", "at_ms", "quote",
          "start_ms", "end_ms", "text", "similarity", "score"}
file     {"path", "title", "transcript", "duration", "duration_ms",
          "passages", "indexed", "missing"}
```

at is the moment to play from, as 0:12:34, and quote what is said there;
`start_ms`, `end_ms` and text are the passage around it. similarity is the cosine
similarity of query and quote, 0 for a search by words; score only orders.
Every path is relative to the root of the index.

serve answers on localhost:8782 unless `-a` and `-p` say otherwise:

```
GET /                    {"root", "model", "files"}
GET /find?q=...&limit=n  result
GET /files               [file]
GET /transcript?path=p   {"path", "segments": [{"start_ms", "end_ms", "text"}]}
```

An error is `{"error": "..."}` with a 4xx or 5xx status. On a loopback address
the server answers only requests for a loopback host, and a page may read its
answers only if it was served from this machine too: the transcripts stay on
it. serve plays nothing and serves no media; the page built on it knows where
the files are.

That is the interface a page or a player is built on; seek itself has none.
[fm](fm.md) builds its search box on it, and
[examples/transcripts](../examples/transcripts/) indexes a recording and
searches it.

## Exit status

seek exits 0 on success, 1 on a failure, and 2 on a usage mistake. Flags go
before the operands; one after them is a usage mistake rather than a path or
a query, and `--` ends the flags for a query that starts with a dash.
