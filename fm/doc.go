// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
fm makes, publishes and plays podcasts from plain directories of audio.

Usage:

	fm serve    [-a addr] [-p port] [-prefix path] [-u url] [-q] [dir]
	fm gen      [-u url] [-p port] [-prefix path] [-f] [-n] [-q] [dir]
	fm init     [-f] [-n] [-q] [dir]
	fm add      [-d show] [-title text] [-mix] [-hear] [-f] [-n] [-q] <url|file>...

There is no database and nothing to register. A podcast is a directory:

	cd ~/Music/gta/radio
	fm serve .

serve prints the feed addresses to subscribe to, one per line, and the
address of the pages: open it in a browser to list the shows, play an
episode, jump between its chapters and read its transcript along with the
audio.

The documentation is the page of fm in the repository: the files of a show,
the .pl descriptor, adding episodes, serving, the search, feeds on disk,
transcripts and the settings. A directory that runs as it is lives in
examples/podcast.

	https://github.com/assanoff/cmd/blob/master/docs/fm.md
*/
package main
