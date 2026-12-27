# fm

`fm` makes, publishes and plays podcasts from plain directories of audio. It
has no Go dependencies and loads no model, and serving needs nothing, not
even ffmpeg. The chapters inside the audio are [media](media.md)'s to write,
and the transcripts it shows come from [ai](ai.md) (`ai hear --files-from
radio/hear.list`).

```sh
go install github.com/assanoff/cmd/fm@latest

cd ~/Music/gta/radio
fm serve .              # feeds for the phone, pages for the browser
fm init .               # an fm.conf template in every show
fm gen .                # the feeds written to disk, to host without fm
fm add -d talks https://youtu.be/...                         # an episode, .pl and art
fm add -d sets -mix 'https://youtube.com/playlist?list=...'  # a playlist as one
```

`fm <command> -h` prints a command's flags, and
`go doc github.com/assanoff/cmd/fm@latest` has the rest: the files of a show,
the `.pl` descriptor, the addresses `serve` answers on, the settings.

## A library of shows

A show is a directory — MP3 files, a `.pl` descriptor beside each one with
its title, description and chapters, a transcript, a cover — and the
library is a directory of shows. There is no database and nothing to
register. `fm serve` renders each feed when a client asks for it and keeps it
until a file of its show changes; the length of an episode comes from its MP3
headers, so a request costs a directory listing, and a client that has the
current feed gets "not modified".

[examples/podcast](../examples/podcast/) is such a library, served as it is.

## Adding episodes

`fm add` puts episodes into a show: a video under its title, with its
description, chapters and art beside it; a playlist as an episode for each
video, or with `-mix` as one, its tracks kept in `.tracks` and joined with a
chapter for each. Files from the disk are copied in or made into MP3s. The
downloading and the converting are [media](media.md)'s, run as a program.
`fm add` prints the command that transcribes what it added, and `-hear` runs
it. What it downloads is yours to answer for, as
[media](media.md#downloading) says, and a feed of it is best kept to your own
devices.

## The pages

The pages list the shows, play an episode with a player that keeps going
while you browse, jump between its chapters and follow its transcript along
with the audio. With `seek` installed and an index over the library
(`seek index -r` at its root), they also find where something was said:
the search box lists the places, and a click plays the episode from that
moment. The feed URLs are the ones `radio` served, and the episode GUIDs stay
the same, so subscriptions made to it carry on without a single episode
downloaded twice.

## Doing things twice

Every command that writes is idempotent: what is there and up to date is
left alone, `-f` does it anyway and `-n` says what would be done. Flags go
before the operands.

## What it replaces

It replaces `radio` and `chapters`, which wrote the same tracklist into a
feed and into the audio with two parsers that read it differently; their
last releases still install. `fm chapters` moved to `media chapters` in fm
0.7.
