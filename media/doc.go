// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Media works on audio and video files with ffmpeg, and leaves each result
beside its source under the same name.

Usage:

	media chapters [--title text] [--cover image] [--pl out.pl] [-f] [-n] [-q] <audio|dir> [tracklist|-]

It is one of the tools of github.com/assanoff/cmd: it knows files and
nothing of what they are for. fm makes podcasts of what it leaves, and
reads the same .pl descriptor.

Standard output carries the paths written, one per line, for the next
program to read; progress and errors go to standard error.

# Chapters

	media chapters set.mp3 set.pl                       # a tracklist file
	media chapters set.mp3                              # the .pl beside it
	yt-dlp --get-description URL | media chapters set.mp3
	media chapters ./mixes                              # each file with its .pl

chapters writes a tracklist into the file as real chapters, which every
player shows. The tracklist is the file named, standard input when it is
named "-" or when something is piped in, or else the .pl beside the audio.
Any line carrying a time counts, leading or trailing, so a whole video
description can be piped in; a .pl is read by its own stricter rule, below.

The audio is stream-copied and keeps its tags, its cover and its date: a
feed dates an episode by its file, and new chapters do not make an episode
new. --title and --cover set those too, and --pl writes the tracklist as a
.pl, which is how a description pasted from a video ends up in a feed.

# The .pl descriptor

	Late Set 12

	Recorded at home, one take.

	1. 0:00:00 Trouble Funk — Pump Me Up
	2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx

The first line is the title. A line that starts with a time, after an
optional index, is a chapter, and may end with a link; the lines before the
first chapter are the description, so "Recorded live at 21:30" stays one.
fm reads the same file with the same code: internal/pl is kept identical in
both, and the repository's make check fails when the copies differ.

# Doing things twice

Every command that writes is idempotent: what is already there and up to
date is left alone and said so. -f (--force) does it anyway, and -n
(--dry-run) says what would be done and changes nothing.

Flags come before the operands: "media chapters set.mp3 --title x" is
refused rather than read as a tracklist named --title. After -- every
argument is an operand, for a file whose name starts with a dash.

# Dependencies

ffmpeg and ffprobe.
*/
package main
