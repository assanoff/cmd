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

`fm <command> -h` prints a command's flags.

## Usage

```sh
fm serve    [-a addr] [-p port] [-prefix path] [-u url] [-q] [dir]
fm gen      [-u url] [-p port] [-prefix path] [-f] [-n] [-q] [dir]
fm init     [-f] [-n] [-q] [dir]
fm add      [-d show] [-title text] [-mix] [-hear] [-f] [-n] [-q] <url|file>...
```

There is no database and nothing to register. A podcast is a directory:

```sh
cd ~/Music/gta/radio
fm serve .
```

serve prints the feed addresses to subscribe to, one per line, and the
address of the pages: open it in a browser to list the shows, play an
episode, jump between its chapters and read its transcript along with the
audio.

## The library

A show is a directory of MP3 files. Everything beside an episode is
optional and found by its name:

```
gta3/                    the show
  fm.conf                its settings
  cover.jpg              its art (or cover.png)
  Chatterbox_FM.mp3      an episode
  Chatterbox_FM.pl       its title, description and chapters
  Chatterbox_FM.jpg      its art (or .png)
  Chatterbox_FM.srt      its transcript: .vtt, .srt, .txt, .html or .md
```

The directory served is either one show, when it holds MP3 files itself, or
a shelf of them, one per subdirectory. A directory whose name starts with `.`
or `_` is never a show: that is where sources and work in progress go.

[examples/podcast](../examples/podcast/) is such a library, served as it is.

## The .pl descriptor

```
Late Set 12

Recorded at home, one take.

1. 0:00:00 Trouble Funk — Pump Me Up
2. 0:04:35 Davy DMX — One for the Treble https://example.com/dmx
```

The first line is the title. A line that starts with a time, after an
optional index, is a chapter, and may end with a link; the lines before the
first chapter are the description. Older descriptors carried a fixed
four-line preamble and were read by position; they read the same here, and
so does one without the blank lines.

[media](media.md) writes the same chapters into the
audio itself, where every player shows them, and writes a `.pl` from a
tracklist or a video description: `media chapters --pl`. Both read the file
with the same code, internal/pl, kept identical in the two and checked by
the repository's make check.

## Adding episodes

```sh
fm add -d talks https://youtu.be/...                  # Title.mp3, its .pl and art
fm add -d lectures 'https://youtube.com/playlist?list=...'
fm add -d sets -mix 'https://youtube.com/playlist?list=...'
fm add -d talks -title 'Day 1' talk.mkv               # Day 1.mp3, from the disk
```

add makes episodes and leaves them in a show, made if it is not there; a
show made by it gets the `fm.conf` template of init. A video's episode is
named by its title, with its description and chapters in a `.pl` and its
picture as its art, and a playlist gives one for each video; a second run
fetches only what is new. `-title` names the one episode, its file and its
`.pl` both. An MP3 from the disk is copied in as it is and anything else made
into one, and either brings along the `.pl`, art and transcript beside it.

`-mix` makes one episode of a playlist. Its tracks are kept in the show, in
`.tracks/<playlist>`, which nothing serves, and joined with a chapter for
each, under the playlist's title, description and cover. Run again, it
fetches what the playlist gained and joins it all anew; an episode that
would come out the same is left alone, and its date with it, so a feed does
not offer it again.

add loads no model: it prints the `ai hear` command that transcribes the new
episodes that came without a transcript, and `-hear` runs it, in the show's
LANGUAGE. A shelf of shows takes no episodes, as one would make it a show
and hide the rest: `-d` names the show. The downloading and the converting
are media's, run as a program: `media fetch`, audio and mix. What is
downloaded is the user's to answer for, as media's documentation says, and
a feed of it is best kept to the user's own devices.

## Serving

serve renders each feed when it is asked for, and keeps it in memory until a
file of its show changes. A request costs a listing of one directory: the
length of an episode comes from its MP3 headers, not from ffprobe, and a
client that already has the current feed gets `304 Not Modified`. Nothing is
written to the library.

The URLs are those the radio command used, so subscriptions made to it keep
working:

```
/radio/<show>/feed.xml               the feed
/radio/<show>/<episode>.chapters.json   chapters, Podcast Index JSON
/radio/<show>/<file>                 the audio, art and transcripts
/s/<show>, /s/<show>/<episode>       the pages
```

Every link in a feed points back at the address the feed was fetched from,
so it works over the local network, a tunnel or a domain alike. The episode
GUIDs do not: they are built on the canonical address (`-u`, `BASE_URL`, or this
machine on the local network), because a GUID that changes is a new episode
to every client, and a client downloads new episodes. A machine whose
address changes should pin `BASE_URL` once.

serve listens on every interface, because the device that subscribes is
never this one. It serves nothing but the shows' files, and nothing hidden.

## The pages

The pages list the shows, play an episode with a player that keeps going
while you browse, jump between its chapters and follow its transcript along
with the audio. With `seek` installed and an index over the library
(`seek index -r` at its root), they also find where something was said:
the search box lists the places, and a click plays the episode from that
moment. The feed URLs are the ones `radio` served, and the episode GUIDs stay
the same, so subscriptions made to it carry on without a single episode
downloaded twice.

## Searching

```sh
seek index -r            # once, at the library's root
fm serve .
```

The pages find where something was said when [seek](seek.md)
is installed and an index covers the library,
at its root or above it: a search box in the header, and `/search?q=...` lists
the places, each playing its episode from its moment. fm keeps one seek
running for the searches, started by the first, which waits for seek to load
its model, and stopped after ten minutes without one. Without seek or an
index serve says why once and the pages have no search box. Indexing is
seek's: run `seek index` again after new transcripts.

## Writing feeds to disk

```sh
fm gen .
```

gen writes the same `feed.xml` and chapters documents serve renders into the
show directories, for hosting the library without fm. A file whose content
would not change is not touched.

## A template to fill in

```sh
fm init .
```

init writes an `fm.conf` into each show for editing by hand, entirely
commented out at the values in use, so it changes nothing until a line is
uncommented. One that exists is left alone.

## Transcripts

fm shows the transcript it finds beside an episode and makes none itself:
[ai hear](ai.md) does, and fm never loads a model. One
list for the whole library names the episodes worth it, each path relative
to the list, with # to leave one out and a note beside it:

```
# radio/hear.list
gta3/Chatterbox_FM.mp3       # talk radio, an hour
# vicecity/Flash_FM.mp3      # music, nothing to read

ai hear --files-from radio/hear.list
```

An episode that has its transcript is skipped, so the same list is run again
as it grows. serve then plays the transcript along with the audio and
announces it in the feed.

## Doing things twice

Every command that writes is idempotent: what is already there and up to
date is left alone and said so. `-f` (`-force`) does it anyway, and `-n`
(`-dry-run`) says what would be done and changes nothing.

Flags come before the operands: `fm serve . -p 8080` is refused rather than
read as a second directory named `-p`. After `--` every argument is an operand,
for a file whose name starts with a dash.

## Settings

A flat KEY=value file, from the most general to the most specific:
`~/.config/fm/config`, then `fm.conf` in a show, then the environment (`FM_`
prefixed), then flags.

```
TITLE=Vice City Radio
AUTHOR=Rockstar North
DESCRIPTION=Every station of GTA Vice City.
LANGUAGE=en-us
CATEGORY=Music
ORDER=name                 newest (the default), oldest or name
```

A show also takes EMAIL, LINK, EXPLICIT and COPYRIGHT. The machine-wide
PORT (3224), PREFIX (`/radio`) and `BASE_URL` belong in `~/.config/fm/config`.

## Dependencies

None for serving, ffmpeg included: lengths come from the MP3 headers. seek
for the search box; media 0.5.1 or later for add, and ai for add `-hear`.

## What it replaces

It replaces `radio` and `chapters`, which wrote the same tracklist into a
feed and into the audio with two parsers that read it differently; their
last releases still install. `fm chapters` moved to `media chapters` in fm
0.7.
