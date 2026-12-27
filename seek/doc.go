// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Seek finds where something was said in audio and video, by meaning as well
as by words, from the transcripts beside the files.

Usage:

	seek [-C dir] <command> [options] [arguments]

The commands are:

	index   index the transcripts beside media files
	find    find where something was said
	ls      list the indexed files
	rm      drop files from the index
	serve   answer searches over HTTP, as JSON

Run "seek <command> -h" for a command's options.

	cd ~/podcasts
	ai hear -r .                    # the transcripts, beside the audio
	seek index -r                   # the index, in ./.seek
	seek find talked about taxes    # the places, best first
	seek find --format json "про налоги"

The documentation is the page of seek in the repository: the index, the
vectors, how a search is answered, the JSON for programs and the HTTP
server, the exit status. A directory that runs as it is lives in
examples/transcripts.

	https://github.com/assanoff/cmd/blob/master/docs/seek.md
*/
package main
