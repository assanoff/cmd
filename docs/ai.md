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
ai <command> [options] [file ...]

ai hear    transcribe speech to text
ai ask     run one prompt against a local language model
ai see     read the text or the contents of pictures and videos
ai recap   summarize text, map-reduce over long input
ai tr      translate text
ai embed   turn lines of text into vectors
ai stack   install and maintain the local model stack
```

`ai <command> -h` prints a command's own flags, and `ai stack <command> -h`
those of one of the stack's.

Inference happens in this process. On its first run the SDK downloads a
llama.cpp or whisper.cpp bundle for this machine and the requested model into
`~/.kronk`, which it shares with the kronk command and the Kronk model server.

## Composing

Every command reads standard input and writes standard output when given no
file arguments, so they compose:

```sh
ai hear lecture.mkv | ai tr | ai recap -s brief
```

Times travel through the pipeline as subtitles. `ai hear` writes SubRip unless
`--format` says otherwise, `ai tr` translates the words of subtitles and leaves
the timings alone, and `ai recap` reads subtitles as timestamped prose — which
is what makes a chapter list say where each chapter starts:

```sh
ai hear lecture.mkv | ai recap -s brief,terms,chapters,facts,tips
```

## Music

Whisper writes each half minute with the text before it as a prompt, and on
music it can fall into a loop: one line, or `[Music]`, over and over to the
end of the recording, with whatever was said meanwhile lost. hear takes four
segments in a row that say the same for a loop and decodes their stretch
again, half a minute at a time from a clean start, together with the audio
whisper jumped on its way into the loop and out of it; what still repeats is
kept once. Whisper also jumps audio with no loop at all, most of all over the
music bed of an ad: twenty seconds or more with no words are decoded again
the same way, and what that finds is taken if it says four words or more. A
music station then takes about as long as speech, half its length or a
little more, where a loop had made it quicker and empty; speech, which
hardly loops or jumps, takes no longer.

## Files and batches

Given file or directory arguments, or a list with `--files-from`, the commands
process those instead. The model is loaded once for the whole run, so a batch
does not pay the load cost per file. A directory contributes the files
directly inside it that match `--ext`; add `-r` to descend into subdirectories.

```sh
ai hear -l en -r ~/podcasts           # every episode.srt beside its audio
ai hear --files-from radio/hear.list  # the episodes a list names
ai recap -s chapters -d notes talks/  # talks/x.srt -> notes/x-recap.md
```

[examples/transcripts](../examples/transcripts/) runs these on a recording of
yours.

A list has one path per line, relative to the directory the list is in. A #
at the start of a line or after a blank begins a comment, so a list keeps the
inputs it does not want this time commented out with a note beside them. A
line may be a glob, which chooses among files by `--ext` as a directory does:

```
# radio/hear.list
gta3/Chatterbox_FM.mp3     # 59:03
# gta3/Head_Radio.mp3      # music, nothing to transcribe
talk_radio/WCTR*
```

A single file argument writes to standard output, or to `-o`. Anything else is a
batch: each input gets its own file, next to the source by default or below `-d`
with the input layout preserved, and standard output carries the resulting
paths, one per line. A file appears whole or not at all: it is written beside
its destination and renamed into place, so an interrupt leaves nothing behind.
Existing files are skipped unless `-f` is given, so re-running an interrupted
batch only does what is left. Use `-n` to print the plan and exit without asking
a model anything.

The format is `--format`, else the one the extension of `-o` names, else the
command's own: SubRip for hear, text for ask; a summary is always Markdown.

## Pictures and videos

`ai see` reads pictures and videos of a screen with a vision model and writes
what they show as Markdown: a slide with its title and its points, text as
text, source code in a code block.

```sh
ai see slide.png                             # to standard output
ai see -p 'what does this chart show?' chart.png
ai see lecture.mp4 > lecture.md              # a video, screen by screen
ai see -r ./course                           # an .md beside every video and picture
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

## Vectors

embed turns each line of its input into one JSON line, its vector by the model
of the embed role and the name of that model:

```sh
printf 'talked about taxes\n' | ai embed --query
```

The model stays loaded while the input is open and each line is answered as
soon as it is read, so a program can keep one embed running beside it as a
co-process. `--query` marks the lines as search queries rather than passages,
which the asymmetric models this is used with embed differently.

That is how [seek](seek.md) searches recordings by meaning:
it indexes the transcripts hear leaves beside the media and keeps one embed
running for the vectors. ai seek, which seek grew out of, is gone since 0.8.

## Models

Models are named by role rather than by name, so no command hard-codes one. The
roles are `fast`, `smart`, `code` and `embed` for text, `see` for pictures and
`asr` and `asr-fast` for speech; they resolve through `~/.config/ai/config`, a
flat KEY=value file, and the process environment overrides it. Anything that is
not a role is passed through as a canonical provider/modelID. ask, recap and tr
use smart unless `-m` names another:

```sh
ai ask -p 'review this design' < design.md
ai ask -m fast -p 'name this note in three words' < note.md
ai ask -m unsloth/Qwen3-1.7B-UD-Q8_K_XL -p hello
```

A bare model id without its provider is rejected by Kronk; use the canonical
form that `ai stack status` lists.

A role can be bound again for one output language by appending its code to
the key: with `AI_MODEL_SMART_EN` set, recap and tr writing English use that
model, and `AI_MODEL_SMART` stays the smart model for every other language.
Models differ by language more than by size — one that summarises English
well may not write Russian at all. `ai stack status` lists such a binding as
`smart:en`, and `ai stack use smart:en X` sets it.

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

## Exit status

ai exits 0 on success, 1 on a failure, 2 on a usage error, and 3 when the
native libraries or the requested model are not installed. In batch mode one
failing input does not stop the others; the run still ends with status 1.

## Flags

Flags are GNU style: `-m` or `--model`, `--max-tokens` with two dashes, and a
value may be attached with = or given as the next argument. Flags may follow
the file arguments as well as precede them.

The [common letters](flags.md) mean what they mean in every tool of this
repository: `-f` force, `-n` a dry run, `-q` quiet, `-r` recursive, `-o` the
output file, `-d` the output directory. Of ai's own, `-m` is the model, `-l`
the language of the input and `-t` the language of the output.

One wrinkle on Windows: `ai` parses its flags with
[go-flags](https://github.com/jessevdk/go-flags), which there renders its own
help and errors in DOS style — `/model`, `/h` — while these pages use
`--model` and `-h`. Both spellings parse, so nothing breaks and no
script has to change; only the generated help disagrees with the prose. The
`forceposix` build tag would align them, at the cost of an install command
nobody would guess and a `gup update` that silently drops it, which is a worse
trade than the mismatch.
