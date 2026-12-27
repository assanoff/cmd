// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Media works on audio and video files with ffmpeg, and leaves each result
beside its source under the same name.

Usage:

	media fetch    [--video] [-l code] [-d dir] [--pl] [--cover] [-f] [-n] [-q] <url>...
	               [-- yt-dlp args]
	media audio    [-o file | -d dir] [-r] [-j n] [-f] [-n] [-q] <video|dir>...
	media trim     [-o file | -d dir | -i] [--suffix text] [--threshold dB] [--min seconds]
	               [-r] [-j n] [-f] [-n] [-q] <audio|dir>...
	media cover    [-o file] [--size pixels] [--at time] [-f] [-n] [-q] <picture|video|url>
	media mix      [-o file] [--title text] [--description text] [--artist name]
	               [--cover image] [-f] [-n] [-q] <dir|audio>...
	media chapters [--title text] [--cover image] [--pl out.pl] [-f] [-n] [-q] <audio|dir> [tracklist|-]
	media shrink   [-o file | -d dir | -i] [--height lines] [-r] [-j n] [-f] [-n] [-q] <video|dir>...

It is one of the tools of github.com/assanoff/cmd: it knows files and
nothing of what they are for. fm makes podcasts of what it leaves, and
reads the same .pl descriptor.

Standard output carries the paths written, one per line, for the next
program to read; progress and errors go to standard error. A result is
written beside its destination and renamed into place, so it appears whole
or not at all.

The documentation is the page of media in the repository: every command in
turn, the .pl descriptor, what is done twice and what media depends on. A
directory that runs as it is lives in examples/mix.

	https://github.com/assanoff/cmd/blob/master/docs/media.md
*/
package main
