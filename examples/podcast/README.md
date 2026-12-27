# podcast: a library of two shows

A podcast is a directory: `fm serve` gives every show of `radio/` a feed for a
podcast client and a page with a player. It needs `fm`, and `media` with
ffmpeg to make the episodes; the port 3224 must be free.

```sh
sh ../tracks.sh                                                  # ./tracks: three tones
media mix --title 'Test Set' -o 'radio/sets/Test Set.mp3' tracks # an episode with chapters
fm add -d radio/tones 'tracks/02. The Sines - Concert A.mp3'     # a file as an episode
fm serve radio                                                   # prints the feeds
```

In another terminal:

```sh
curl http://localhost:3224/radio/sets/feed.xml
curl http://localhost:3224/radio/sets/Test%20Set.chapters.json
```

To host the library without fm, by any web server:

```sh
fm gen -n radio      # the files it would write
fm gen radio         # feed.xml and the chapters beside the episodes
```

What to look at:

- `fm serve` prints a feed address for each show, with the address of this
  machine on the local network: paste one into a podcast client on a phone.
  The address it says to open is the pages: the shows, and the episode with
  its chapters to jump between.
- [radio/sets/fm.conf](radio/sets/fm.conf): the title, the author and the
  category of a show. `radio/tones` was made by `fm add` and has a template
  of them, every line commented out, so its title is the name of its
  directory.
- `radio/sets/Test Set.pl`, written by `media mix`: the chapters of the feed
  and of the page come from it.
- Nothing was registered and there is no database: put another MP3 into a
  show, and it is in the feed at the next request.
- `fm add` and `fm gen` again change nothing: what is there is left alone.
