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
	see     read the text or the contents of pictures and videos
	recap   summarize text, map-reduce over long input
	tr      translate text
	embed   turn lines of text into vectors
	stack   install and maintain the local model stack

Run "ai <command> -h" for a command's own flags, and "ai stack <command> -h"
for one of the stack's.

Inference happens in this process. On its first run the SDK downloads a
llama.cpp or whisper.cpp bundle for this machine and the requested model into
~/.kronk, which it shares with the kronk command and the Kronk model server.

The documentation is the page of ai in the repository: pipelines, batches
and lists of files, music, pictures and videos, vectors, the roles and their
models, the exit status and the flags. A directory that runs as it is lives
in examples/transcripts.

	https://github.com/assanoff/cmd/blob/master/docs/ai.md
*/
package main
