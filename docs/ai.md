# ai

`ai` runs language and speech models locally through
[Kronk](https://github.com/ardanlabs/kronk) — llama.cpp for text and whisper.cpp
for speech. There is no server and no Python: the SDK downloads the native
libraries and model files on first use and runs inference in-process.

```sh
go install github.com/assanoff/cmd/ai@latest
ai stack install          # the libraries and the models, once
```

```
ai hear    transcribe speech to text
ai ask     run one prompt against a local language model
ai see     read the text or the contents of pictures and videos
ai recap   summarize text, map-reduce over long input
ai tr      translate text
ai embed   turn lines of text into vectors
ai stack   install and maintain the local model stack
```

`ai <command> -h` prints a command's flags, and
`go doc github.com/assanoff/cmd/ai@latest` has the rest.

## Pipelines

Each command reads standard input and writes standard output when given no
arguments, so they compose:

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

## Files and batches

Given file or directory arguments, or a list of files with `--files-from`, they
process those instead, loading the model once for the whole batch. Each result
goes beside its input, written whole or not at all; one that is already there
is skipped unless `-f` is given, and `-n` prints the plan.

```sh
ai hear -l en -r ~/podcasts           # every episode.srt beside its audio
ai hear --files-from radio/hear.list  # the episodes a list names
ai recap -s chapters -d notes talks/  # talks/x.srt -> notes/x-recap.md
```

[examples/transcripts](../examples/transcripts/) runs these on a recording of
yours.

## Music

On music whisper can fall into a loop, one line or `[Music]` to the end of
the recording, losing whatever was said meanwhile. `ai hear` decodes such a
stretch again half a minute at a time from a clean start, which brings back
the DJ between the songs. Whisper also jumps audio, on its way into a loop
and over the music bed of an ad: the audio it jumped goes along with the
loop, and twenty seconds or more with no words are decoded again the same
way. A music station then takes about as long as speech, half its length or
a little more; speech, which hardly loops or jumps, takes no longer.

## Pictures and videos

`ai see` reads pictures and videos of a screen with a vision model and writes
what they show as Markdown: a slide with its title and its points, text as
text, source code in a code block.

```sh
ai see slide.png                             # to standard output
ai see -p 'what does this chart show?' chart.png
ai see lecture.mp4                           # lecture.md beside it
ai see -r ./course                           # every video and picture there
```

A video is read through ffmpeg, screen by screen: one quick pass finds where
the picture changes, then one frame of every screen is read, the last, where
a slide that builds up is complete. Each screen is written under a heading
with the time it appeared at. `--still` is how many seconds a screen must
stand to be read at all, and `--every` how often a screen that keeps
changing is read.

The model is the one of the `see` role, and it must be one that takes
pictures, such as Qwen3.5 or Gemma 4; no other role stands in for it:

```sh
ai stack use see unsloth/Qwen3.5-4B-UD-Q4_K_XL
```

## Models

Roles (`fast`, `smart`, `see`, `asr`, ...) map to concrete model names through
`~/.config/ai/config`, so nothing hard-codes a model. `ask`, `recap` and `tr`
use `smart` unless `-m` names another.

```sh
ai stack install          # libraries plus every model a role names
ai stack status           # what is installed, what each role resolves to
ai stack doctor           # check the whole thing end to end
ai stack use smart X      # point a role at a different model
ai stack use smart:en Y   # a different one for output written in English
```

`ai --version` prints the Kronk version the binary was built against, and
`ai stack update` brings the native libraries to match it.

If the binaries `ai` replaced (`ai-ask`, `ai-hear`, `ai-sum`, `ai-tr`,
`ai-stack`) are still on your `PATH` they will keep pulling the shared
`~/.kronk` bundle back to whatever SDK they were built against. `ai stack
doctor` names them; remove them.

## Vectors

`ai embed` turns lines into vectors, one JSON line each, and keeps the model
loaded for as long as its input is open; it is what [seek](seek.md) runs as a
co-process to search recordings by meaning.

```sh
printf 'talked about taxes\n' | ai embed --query
```

## Flags and exit status

The [common flags](flags.md) mean in `ai` what they mean everywhere. Of its
own, `-m` is the model, `-l` the input's language and `-t` the output's. The
exit status is 0 on success, 1 on failure, 2 on a usage mistake and 3 for a
model stack that is not installed.

One wrinkle on Windows: `ai` parses its flags with
[go-flags](https://github.com/jessevdk/go-flags), which there renders its own
help and errors in DOS style — `/model`, `/h` — while these pages and every
`doc.go` use `--model` and `-h`. Both spellings parse, so nothing breaks and no
script has to change; only the generated help disagrees with the prose. The
`forceposix` build tag would align them, at the cost of an install command
nobody would guess and a `gup update` that silently drops it, which is a worse
trade than the mismatch.
