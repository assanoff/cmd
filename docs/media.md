# media

`media` works on audio and video files with ffmpeg and leaves each result
beside its source. It knows files and nothing of what they are for; `fm`
makes podcasts of what it leaves.

```sh
go install github.com/assanoff/cmd/media@latest

media fetch -d ./tracks 'https://youtube.com/playlist?list=...'  # 007. Title.mp3 each
media fetch --video -l ru https://youtu.be/...         # the video, dubbed in Russian
media fetch --pl --cover https://youtu.be/...          # and Title.pl, Title.jpg beside it
media audio -r ~/courses                               # lecture.mp3 beside each video
media trim -d ./trimmed ./tracks                       # the silence off their starts
media cover --at 4:10 lecture.mkv                      # a square frame, lecture.jpg
media cover https://youtu.be/...                       # a square thumbnail, cover.jpg
media mix --title 'Late Set 12' ./tracks               # one file, its chapters and .pl
media chapters set.mp3 set.pl                          # a tracklist into the file
media shrink -i -r ~/courses                           # HEVC at 720p, originals to the trash
yt-dlp --get-description URL | media chapters set.mp3  # a video's description
```

It needs ffmpeg and ffprobe; `fetch` and a cover from a URL also need yt-dlp,
and node for the checks YouTube puts its pages behind. `media <command> -h`
prints a command's flags.

## Usage

```sh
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
```

Standard output carries the paths written, one per line, for the next
program to read; progress and errors go to standard error. A result is
written beside its destination and renamed into place, so it appears whole
or not at all.

## Downloading

```sh
media fetch https://youtu.be/...                    # Title.mp3
media fetch -d ./tracks 'https://youtube.com/playlist?list=...'
media fetch --video -l ru https://youtu.be/...      # Title.mp4, dubbed in Russian
media fetch -n -d ./tracks URL                      # what is new in a playlist
media fetch URL -- --playlist-items 1-3             # the rest goes to yt-dlp
media fetch --pl --cover URL                        # and Title.pl, Title.jpg
```

fetch downloads with yt-dlp the sound of videos, as an MP3 of the quality
audio writes, at 44.1 kHz so that a playlist's tracks share a format and mix
joins them by stream copy. With `--video` it downloads the videos, as MP4 of up
to 1080p, in H.264 and AAC where the site has them, which every player plays.
`-l` takes the audio track in that language where a video has several, and the
original otherwise.

A playlist's files are named `007. Title`, so that their names keep the
playlist's order; mix leaves the number out of its chapters. A URL of a video
inside a playlist means that video: the playlist has a URL of its own. The
artist is tagged only where the site knows it, not as the channel that
uploaded the video.

What was downloaded is listed in the directory, in `.fetched-audio` or
`.fetched-video`, and a second run fetches only what is new without asking the
site about the rest; `-f` fetches all of it again. The paths fetched are printed
on standard output, and yt-dlp's progress and errors go to standard error.
After `--` the arguments go to yt-dlp as they are.

What fetch downloads is the user's to answer for. YouTube's terms allow a
download only where YouTube offers one or with permission, and copyright
decides what a copy may be used for: one served beyond the user's own
devices is being distributed. fetch gives yt-dlp no account cookies, so it
downloads as a signed-out browser would and no account is at stake; a site
that sees too much of it slows or stops the downloads from that address for
a while, and yt-dlp's `--sleep-requests` after `--` spaces them out.

`--pl` writes beside each download a `.pl` of what the site says of it: the
title, the description with any tracklist taken out of it and the page's
address put in, and the chapters, the site's own where it has them and read
off the description where it has not; `media chapters` then writes them into
the file. `--cover` squares the video's picture
beside it, 1400 pixels a side. A playlist's own go into the directory as
`.playlist.pl` and `.playlist.jpg`, hidden, so that a mix of the directory
leaves them out and can take its title, description and cover from them.

## Sound out of a video

```sh
media audio lecture.mkv                  # lecture.mp3 beside it
media audio -r -d ~/audio ~/courses      # every video below, into ~/audio
```

audio writes the sound of each video as an MP3, VBR quality 2: about 190
kbit/s, as good as the sound of a video gets. A directory gives the videos
directly in it, and all of those below it with `-r`. `-d` puts the results below
another directory, laid out as their sources are.

## Silence off the start

```sh
media trim -n ./tracks                   # what would be cut, and how much
media trim ./tracks                      # track-trim.mp3 beside each that has some
media trim -d ./trimmed ./tracks         # every track, cut or not, into ./trimmed
media trim -i ./tracks                   # in place, the originals kept as .bkp
```

trim cuts off the silence a file opens with: anything quieter than
`--threshold` (-40dB) for at least `--min` (half a second). Only the silence
that opens the file: a pause further on is part of the recording, and
cutting from there would throw the opening away. The cut is a stream copy,
so what is left is bit-identical, and it lands on the frame boundary nearest
the point, some 26 ms apart in an MP3.

Beside its source a result is written only for a file that had something to
cut. Into `-o` or `-d` every file goes, cut or not, so that whatever reads the
directory next, a mix for one, finds all of them. `-i` keeps the first
original as `.bkp`, and keeps the file's date: a feed dates an episode by its
file, and a second of silence less does not make an episode new.

## Cover art

```sh
media cover photo.png                    # photo.jpg, 1400×1400
media cover --at 4:10 lecture.mkv        # a frame of the video
media cover https://youtu.be/...         # the video's thumbnail, as cover.jpg
```

Podcast art has to be square: Apple rejects anything else, and players crop
a picture that is not somewhere unhelpful. A video frame or a thumbnail is
16:9, so cover scales the picture until its short side fits and takes the
middle rather than squashing it. `--size` changes the side, 1400 by default,
which is what Apple asks for. A cover never takes its source's place:
`photo.jpg` gets `photo-1400.jpg`.

## Many files at once

audio and trim work on several files at a time, `-j` of them, half the
machine's threads by default: each ffmpeg keeps one core busy and waits on
the disk otherwise. The paths they print come out in the order of their
inputs, whatever order the files finish in, and a file that fails is
reported while the rest go on.

## One file of many

```sh
media mix -n ./tracks                               # the tracklist it would write
media mix --title 'Late Set 12' --cover cover.jpg ./tracks
media mix -o set.mp3 intro.mp3 ./tracks outro.mp3   # an order of its own
```

mix joins tracks into one file, a DJ set or a run of short episodes, and
writes where each starts twice: as chapters inside the file, which every
player shows, and as a `.pl` beside it, which fm reads. A directory gives the
audio files directly in it in the order a file manager shows them, `2`
before `10`; files named outright keep the order they are named in. The
mix goes into the current directory, named after `--title` or after the one
directory it is made of; `-o` names it.

A chapter is named `Artist — Track` from the track's tags, or else from its
name, which for a rip is `Artist - Track.mp3`. The `007. ` a downloader puts
in front of a name to keep a playlist's order is left out, and so are the
fullwidth lookalikes yt-dlp writes on Windows for the characters a name
cannot hold. `--artist` names the artist of a track that carries none.

Tracks that share a codec, a sample rate and channels the mix's container
takes are joined by stream copy, and sound as they did. Each chapter then
starts where the frames before it end, the encoder's padding included: that
padding stays in at every join, and a set timed by the tracks' playing
lengths would drift a second or two by its end. Tracks that differ are
encoded again, as audio does, in stereo when any track is and at the sample
rate most of them have. Every track is measured before anything is written,
so `-n` shows the real timecodes, and a broken file fails the run before an
hour of encoding rather than after.

A mix is up to date while its `.pl` reads as it would now and it is newer than
its tracks and its cover; then mix leaves it alone.

[examples/mix](../examples/mix/) joins three tracks.

## Chapters

```sh
media chapters set.mp3 set.pl                       # a tracklist file
media chapters set.mp3                              # the .pl beside it
yt-dlp --get-description URL | media chapters set.mp3
media chapters ./mixes                              # each file with its .pl
```

chapters writes a tracklist into the file as real chapters, which every
player shows. The tracklist is the file named, standard input when it is
named `-` or when something is piped in, or else the `.pl` beside the audio.
Any line carrying a time counts, leading or trailing, so a whole video
description can be piped in; a `.pl` is read by its own stricter rule, below.

The audio is stream-copied and keeps its tags, its cover and its date: a
feed dates an episode by its file, and new chapters do not make an episode
new. `--title` and `--cover` set those too, and `--pl` writes the tracklist as a
`.pl`, which is how a description pasted from a video ends up in a feed.

## Smaller videos

```sh
media shrink -n -r ~/courses                        # what would be shrunk
media shrink lecture.mkv                            # lecture-small.mp4 beside it
media shrink -i -r ~/courses                        # in place, the originals into the trash
```

shrink writes videos as HEVC no taller than 720 lines (`--height`) and no
faster than 30 frames a second, with the sound as AAC at 96 kbit/s, stereo
at most; text subtitles, chapters and tags stay. A 1080p H.264 lecture comes
out at about a twelfth of its size, VMAF 84 against the original.

It encodes on the graphics chip where there is one: Intel Quick Sync, NVIDIA
NVENC or Apple's VideoToolbox, whichever answers first, and libx265 where none
does. With Quick Sync the frames are decoded and scaled on the chip as well,
an hour of 1080p in under four minutes; a codec it does not decode, DivX in an
AVI for one, is decoded in software instead. Two videos are worked on at once
(`-j`), which gets a third more out of the chip than one.

A video in HEVC or AV1 already, and no taller than `--height`, is small
already and left alone; so is one whose result would keep more than nine
tenths of its size. Beside its source a result takes the suffix `-small`;
into `-o` or `-d` it keeps its name, as an MP4, and what is small already is
copied there as it is. `-i` replaces each video and its date stays: the
original goes into the trash, where it can be had back, rather than beside
the result as trim's `.bkp` does, since there it would keep the very space
shrinking is for.

## The .pl descriptor

```
Late Set 12

Recorded at home, one take.

1. 0:00:00 Trouble Funk — Pump Me Up
2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx
```

The first line is the title. A line that starts with a time, after an
optional index, is a chapter, and may end with a link; the lines before the
first chapter are the description, so `Recorded live at 21:30` stays one.
fm reads the same file with the same code: internal/pl is kept identical in
both, and the repository's make check fails when the copies differ: `radio`
and `chapters` once read one tracklist two ways.

## Doing things twice

Every command that writes is idempotent: what is already there and up to
date is left alone and said so. `-f` (`--force`) does it anyway, and `-n`
(`--dry-run`) says what would be done and changes nothing.

Flags come before the operands: `media chapters set.mp3 --title x` is
refused rather than read as a tracklist named `--title`. After `--` every
argument is an operand, for a file whose name starts with a dash.

## Dependencies

ffmpeg and ffprobe. For fetch and a cover from a URL, yt-dlp, and node for
the checks YouTube puts its pages behind.
