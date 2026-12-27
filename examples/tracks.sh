#!/bin/sh
# Writes three short tracks into the directory named, ./tracks without one:
# tones, in place of the music a repository cannot hold. Needs ffmpeg.
set -eu

dir=${1:-tracks}
mkdir -p "$dir"

# track NUMBER ARTIST TITLE HERTZ SECONDS
track() {
	ffmpeg -loglevel error -y -f lavfi -i "sine=frequency=$4:duration=$5" \
		-ar 44100 -ac 2 -q:a 6 -metadata artist="$2" -metadata title="$3" \
		"$dir/$1. $2 - $3.mp3"
	echo "$dir/$1. $2 - $3.mp3"
}

track 01 'The Sines' 'Low A' 220 20
track 02 'The Sines' 'Concert A' 440 15
track 03 'Square One' 'High A' 880 25
