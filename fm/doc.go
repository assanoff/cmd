// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
fm makes, publishes and plays podcasts from plain directories of audio.

Usage:

	fm serve    [-a addr] [-p port] [-prefix path] [-u url] [-q] [dir]
	fm gen      [-u url] [-p port] [-prefix path] [-f] [-n] [-q] [dir]
	fm chapters [-t title] [-i cover] [-l list] [-p out.pl] [-f] [-n] [-q] <audio|dir> [tracklist]
	fm init     [-f] [-n] [-q] [dir]
	fm hear     [-m model] [-f] [-n] [-q] [dir|audio...]

There is no database and nothing to register. A podcast is a directory:

	cd ~/Music/gta/radio
	fm serve .

serve prints the feed addresses to subscribe to, one per line, and the
address of the pages: open it in a browser to list the shows, play an
episode, jump between its chapters and read its transcript along with the
audio.

# The library

A show is a directory of MP3 files. Everything beside an episode is
optional and found by its name:

	gta3/                    the show
	  fm.conf                its settings
	  fm.hear                the episodes to transcribe
	  cover.jpg              its art (or cover.png)
	  Chatterbox_FM.mp3      an episode
	  Chatterbox_FM.pl       its title, description and chapters
	  Chatterbox_FM.jpg      its art (or .png)
	  Chatterbox_FM.srt      its transcript: .vtt, .srt, .txt, .html or .md

The directory served is either one show, when it holds MP3 files itself, or
a shelf of them, one per subdirectory. A directory whose name starts with "."
or "_" is never a show: that is where sources and work in progress go.

# The .pl descriptor

	Late Set 12

	Recorded at home, one take.

	1. 0:00:00 Trouble Funk — Pump Me Up
	2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx

The first line is the title. A line that starts with a time, after an
optional index, is a chapter, and may end with a link; the lines before the
first chapter are the description. Older descriptors carried a fixed
four-line preamble and were read by position; they read the same here, and
so does one without the blank lines.

# Serving

serve renders each feed when it is asked for, and keeps it in memory until a
file of its show changes. A request costs a listing of one directory: the
length of an episode comes from its MP3 headers, not from ffprobe, and a
client that already has the current feed gets "304 Not Modified". Nothing is
written to the library.

The URLs are those the radio command used, so subscriptions made to it keep
working:

	/radio/<show>/feed.xml               the feed
	/radio/<show>/<episode>.chapters.json   chapters, Podcast Index JSON
	/radio/<show>/<file>                 the audio, art and transcripts
	/s/<show>, /s/<show>/<episode>       the pages

Every link in a feed points back at the address the feed was fetched from,
so it works over the local network, a tunnel or a domain alike. The episode
GUIDs do not: they are built on the canonical address (-u, BASE_URL, or this
machine on the local network), because a GUID that changes is a new episode
to every client, and a client downloads new episodes. A machine whose
address changes should pin BASE_URL once.

serve listens on every interface, because the device that subscribes is
never this one. It serves nothing but the shows' files, and nothing hidden.

# Searching

	seek index -r            # once, at the library's root
	fm serve .

The pages find where something was said when seek
(github.com/assanoff/cmd/seek) is installed and an index covers the library,
at its root or above it: a search box in the header, and /search?q=... lists
the places, each playing its episode from its moment. fm keeps one seek
running for the searches, started by the first, which waits for seek to load
its model, and stopped after ten minutes without one. Without seek or an
index serve says why once and the pages have no search box. Indexing is
seek's: run seek index again after new transcripts.

# Writing feeds to disk

	fm gen .

gen writes the same feed.xml and chapters documents serve renders into the
show directories, for hosting the library without fm. A file whose content
would not change is not touched.

# Chapters inside the audio

	fm chapters set.mp3 set.pl                       # a tracklist file
	fm chapters set.mp3                              # the .pl beside it
	yt-dlp --get-description URL | fm chapters set.mp3
	fm chapters ./mixes                              # each file with its .pl

chapters writes a tracklist into the file as real chapters, which every
player shows. Any line carrying a time counts, leading or trailing, so a
whole video description can be piped in. The audio is stream-copied and
keeps its tags, its cover and its date: a feed dates an episode by its file,
and new chapters do not make an episode new. -p writes the tracklist as a .pl
too, which is how a description pasted from a video ends up in a feed.

# Templates to fill in

	fm init .

init writes two files into each show for editing by hand, both entirely
commented out, so they change nothing until a line is uncommented: fm.conf
with every setting at the value in use, and fm.hear with every episode, its
title and its length. An fm.conf that exists is left alone. An fm.hear that
exists only grows, by the episodes it does not mention yet, so running init
again after adding episodes keeps what was marked.

# Transcripts

	fm hear .                                        # what fm.hear marks
	fm hear radio/talk/K_Chat.mp3                    # this one, marked or not

hear transcribes episodes into <episode>.srt beside their audio, which serve
then shows along with the player and announces in the feed. A directory
gives the episodes its shows' fm.hear files mark, one per line, with * and
other patterns allowed; a file named on the command line goes whatever the
list says. An episode that has its .srt or .vtt is skipped.

The work is done by "ai hear", started once per episode: fm never loads a
model itself. The transcript takes its name only once it is complete, so an
interrupted run leaves nothing that looks finished. A show whose fm.conf
sets LANGUAGE tells the recogniser what is spoken; otherwise it guesses.

# Doing things twice

Every command that writes is idempotent: what is already there and up to
date is left alone and said so. -f (-force) does it anyway, and -n (-dry,
-dry-run) says what would be done and changes nothing.

# Settings

A flat KEY=value file, from the most general to the most specific:
~/.config/fm/config, then fm.conf in a show, then the environment (FM_
prefixed), then flags.

	TITLE=Vice City Radio
	AUTHOR=Rockstar North
	DESCRIPTION=Every station of GTA Vice City.
	LANGUAGE=en-us
	CATEGORY=Music
	ORDER=name                 newest (the default), oldest or name

A show also takes EMAIL, LINK, EXPLICIT and COPYRIGHT. The machine-wide
PORT (3224), PREFIX (/radio) and BASE_URL belong in ~/.config/fm/config.

# Dependencies

None to serve. seek for the search box, ffmpeg and ffprobe for chapters, and
ai (github.com/assanoff/cmd/ai) for hear.
*/
package main
