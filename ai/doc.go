// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
ai runs language and speech models locally, through the Kronk SDK.

Usage:

	ai <command> [options] [file ...]

The commands are:

	hear    transcribe speech to text
	ask     run one prompt against a local language model
	recap   summarize text, map-reduce over long input
	tr      translate text
	embed   turn lines of text into vectors
	seek    find where something was said in audio and video
	stack   install and maintain the local model stack

Run "ai <command> -h" for a command's own flags, and "ai stack <command> -h"
for one of the stack's.

Inference happens in this process. On its first run the SDK downloads a
llama.cpp or whisper.cpp bundle for this machine and the requested model into
~/.kronk, which it shares with the kronk command and the Kronk model server.

# Composing

Every command reads standard input and writes standard output when given no
file arguments, so they compose:

	ai hear lecture.mkv | ai tr | ai recap -s brief

Times travel through the pipeline as subtitles. "ai hear" writes SubRip unless
--format says otherwise, "ai tr" translates the words of subtitles and leaves
the timings alone, and "ai recap" reads subtitles as timestamped prose — which
is what makes a chapter list say where each chapter starts:

	ai hear lecture.mkv | ai recap -s brief,terms,chapters,facts,tips

Given file or directory arguments, or a list with --files-from, the commands
process those instead. The model is loaded once for the whole run, so a batch
does not pay the load cost per file. A directory contributes the files
directly inside it that match --ext; add -r to descend into subdirectories.

A list has one path per line, relative to the directory the list is in. A #
at the start of a line or after a blank begins a comment, so a list keeps the
inputs it does not want this time commented out with a note beside them. A
line may be a glob, which chooses among files by --ext as a directory does:

	# radio/hear.list
	gta3/Chatterbox_FM.mp3     # 59:03
	# gta3/Head_Radio.mp3      # music, nothing to transcribe
	talk_radio/WCTR*

A single file argument writes to standard output, or to -o. Anything else is a
batch: each input gets its own file, next to the source by default or below -d
with the input layout preserved, and standard output carries the resulting
paths, one per line. A file appears whole or not at all: it is written beside
its destination and renamed into place, so an interrupt leaves nothing behind.
Existing files are skipped unless -f is given, so re-running an interrupted
batch only does what is left. Use -n to print the plan and exit without asking
a model anything.

The format is --format, else the one the extension of -o names, else the
command's own: SubRip for hear, text for ask; a summary is always Markdown.

# Vectors

embed turns each line of its input into one JSON line, its vector by the model
of the embed role and the name of that model:

	printf 'talked about taxes\n' | ai embed --query

The model stays loaded while the input is open and each line is answered as
soon as it is read, so a program can keep one embed running beside it as a
co-process. --query marks the lines as search queries rather than passages,
which the asymmetric models this is used with embed differently.

# Searching recordings

seek indexes media once and then finds the places where something was said,
by meaning as well as by words:

	ai seek index -r ~/podcasts
	ai seek "talked about taxes"
	ai seek --format json -L 5 "про налоги"
	ai seek web

index uses the transcript beside a file when "ai hear" left one there,
and runs whisper when it did not. Each transcript is cut into minute-long
overlapping passages, embedded by the model of the embed role, and stored in
one SQLite file with sqlite-vec for the vectors and FTS5 for the words; both
are the CGo-free builds from modernc.org. A search merges the passages nearest
to the query with those that share its words, and prints each as a file and
the time in it: not the start of the passage but the ten seconds of it nearest
the query, whose vectors were stored beside the passages'. web serves the same
search on localhost, with a player that opens at the moment found.

An index belongs to the embedding model that built it: a search loads that
model whatever the embed role says now, and index refuses to add vectors from
another one.

# Models

Models are named by role rather than by name, so no command hard-codes one.
The roles are "fast", "smart", "code" and "embed" for text and "asr" and
"asr-fast" for speech; they resolve through ~/.config/ai/config, a flat
KEY=value file, and the process environment overrides it. Anything that is not
a role is passed through as a canonical provider/modelID:

	ai ask -m smart -p 'review this design' < design.md
	ai ask -m unsloth/Qwen3-1.7B-UD-Q8_K_XL -p hello

A bare model id without its provider is rejected by Kronk; use the canonical
form that "ai stack status" lists.

A role can be bound again for one output language by appending its code to
the key: with AI_MODEL_SMART_EN set, recap and tr writing English use that
model, and AI_MODEL_SMART stays the smart model for every other language.
Models differ by language more than by size — one that summarises English
well may not write Russian at all. "ai stack status" lists such a binding as
"smart:en", and "ai stack use smart:en X" sets it.

	ai stack install        install the libraries and every model a role names
	ai stack status         what is installed, what each role resolves to
	ai stack doctor         check the whole thing end to end
	ai stack use smart X    point a role at a different model

# Exit status

ai exits 0 on success, 1 on a failure, 2 on a usage error, and 3 when the
native libraries or the requested model are not installed. In batch mode one
failing input does not stop the others; the run still ends with status 1.

# Flags

Flags are GNU style: -m or --model, --max-tokens with two dashes, and a value
may be attached with = or given as the next argument. Flags may follow the
file arguments as well as precede them.

The common letters mean what they mean in every tool of this repository: -f
force, -n a dry run, -q quiet, -r recursive, -o the output file, -d the output
directory. Of ai's own, -m is the model, -l the language of the input and -t
the language of the output.

# Layout

The implementation lives under internal/, split so that the parts that talk to
the SDK are in one place each:

	internal/cli       exit codes, progress, the batch driver, input and output
	internal/llm       the Kronk engine: every text model goes through it
	internal/asr       the Bucky engine: every speech model does
	internal/config    ~/.config/ai/config and the role table
	internal/chunk     token-aware splitting
	internal/subs      SubRip and WebVTT
	internal/index     the seek index: transcripts, passages, vectors, words
	internal/walk      arguments to jobs, and where each result goes
	internal/prompt    prompt templates and the language table
	internal/cmd/*     one package per subcommand: flags and control flow

This was five separate commands and five separate modules before, each with its
own copy of the config reader, the model loader and the directory walker. The
copies had already drifted — the same role resolved to different models
depending on which command you asked — which is what the single core is for.
*/
package main
