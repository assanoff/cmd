# How the media commands fit together

`ai` and `fm` began as one podcast pipeline. They are becoming a set of media
tools that applications are built from, in two layers:

```
apps    fm     podcasts             serve · gen · init · add
        am     notes and courses    add · serve
        ────────── contracts: files beside the media, formats, flags ──────────
tools   ai     models               hear · see · tr · recap · ask · embed · img · stack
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

## Contracts

- Results sit beside the media under its base name: `talk.mp3` gets
  `talk.srt`, `talk.txt`, `talk.md`, `talk.jpg`, and in `fm` `talk.pl`.
- An index lives in `.seek/` at the root of the directory it covers. `seek
  find` looks for it upwards from the current directory, the way git finds
  `.git`.
- SRT carries timed text, JSON Lines carries records, Markdown carries notes,
  and chapters are `0:00:00 Title` lines.
- A pipe joins programs when the chain runs at most one model. Between two
  models the hand-off goes through files; otherwise both sit in memory at once.

The flags they share are in [flags.md](flags.md).
