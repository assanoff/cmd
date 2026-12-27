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
prints a command's flags, and `go doc github.com/assanoff/cmd/media@latest`
has the rest.

## Downloading

`fetch` downloads through yt-dlp: the sound as MP3 at 44.1 kHz, which `mix`
joins without encoding again, or with `--video` an MP4 in H.264 and AAC. A
second run fetches only what is new, and everything after `--` goes to
yt-dlp. `--pl` and `--cover` write beside each file a `.pl` of its title,
description and chapters and a square cover from its picture; a playlist's
own go into `.playlist.pl` and `.playlist.jpg`.

What `fetch` downloads is yours to answer for. YouTube's terms allow a
download only where YouTube offers one or with permission, and copyright
decides what a copy may be used for: one served beyond your own devices is
being distributed. `media` gives yt-dlp no account cookies, so it downloads
as a signed-out browser would and no account is at stake; a site that sees
too much of it slows or stops the downloads from that address for a while.

## Sound, silence and covers

`audio` and `trim` work on several files at once, half the machine's threads
by default (`-j`), and print the paths they write in the order of their
inputs. `trim` cuts only the silence that opens a file, by stream copy; `-i`
replaces the files, keeping the originals as `.bkp` and their dates. A cover
is scaled until its short side fits and its middle taken, never squashed.

## One file of many

`mix` joins tracks by stream copy when they share a format and times each
chapter by the frames before it, padding included, so a long set does not
drift; tracks that differ are encoded again. It names chapters from the
tags, or from `Artist - Track.mp3`, and writes them into the file and into a
`.pl` beside it. [examples/mix](../examples/mix/) joins three tracks.

## Smaller videos

`shrink` writes HEVC at up to 720p on the graphics chip where there is one
(Quick Sync, NVENC, VideoToolbox) and with libx265 where there is none: a
1080p H.264 lecture comes out at a twelfth of its size. `-i` puts the
originals into the trash, where they can be had back.

## Chapters and the .pl

A chapter is any line that carries a time, leading or trailing, so a whole
video description will do; a `.pl` is read by its own stricter rule. The
audio is stream-copied and keeps its tags, its cover and its date. `fm` and
`media` read a `.pl` with the same code, one file copied into both modules,
and `make check` fails when the copies differ: `radio` and `chapters` once
read one tracklist two ways.
