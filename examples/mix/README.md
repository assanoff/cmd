# mix: tracks into one file with chapters

`media mix` joins the tracks of a directory into one file, a DJ set or an
album, and writes where each starts: as chapters inside the file and as a
`.pl` beside it. It needs `media` and ffmpeg.

```sh
sh ../tracks.sh                       # ./tracks: three tones with tags
media mix -n tracks                   # the tracklist it would write
media mix --title 'Test Set' tracks   # Test Set.mp3 and Test Set.pl
```

A cover and chapters of your own:

```sh
ffmpeg -loglevel error -f lavfi -i testsrc2=size=1280x720 -frames:v 1 picture.png
media cover picture.png               # picture.jpg, 1400×1400
media mix --title 'Test Set' --cover picture.jpg tracks
media chapters -f --pl 'Test Set.pl' 'Test Set.mp3' tracklist.txt
```

What to look at:

- `Test Set.pl`: the title, a description and a line for each track with its
  time. [fm](../podcast/) reads it to show the chapters of an episode.
- The chapters are in the file too, where every player shows them:
  `ffprobe -loglevel error -show_chapters 'Test Set.mp3'`.
- `media mix -n` prints the real timecodes: every track is measured before
  anything is written. "by stream copy" means that the tracks share a format
  and nothing was encoded again.
- The second `media mix` joins again only because the cover is new. Run it a
  third time: `up to date`.
- `picture.png` is 16:9 and `picture.jpg` is square: the middle is taken, and
  nothing is squashed.
- [tracklist.txt](tracklist.txt): any text with a time in a line is a
  tracklist, so the description of a video can be pasted as it is. A line
  without a time is skipped.
