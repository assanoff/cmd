# transcripts: a recording transcribed, summarized and searched

`ai hear` writes a transcript beside a recording, `ai recap` summarizes it,
and `seek` finds the moment something was said. It needs `ai` with its
models (`ai stack install`, several gigabytes, once), `seek`, and a recording
of speech of yours: a lecture, a voice memo, a podcast episode.

```sh
mkdir talks
cp ~/Downloads/lecture.mp3 talks/     # anything ffmpeg reads, a video too

ai hear -n --files-from hear.list     # the plan: what would be written
ai hear -l en --files-from hear.list  # talks/lecture.srt beside the audio
ai recap -s brief,chapters talks/lecture.srt
ai recap -s brief -d notes talks      # notes/lecture-recap.md for each
```

Then the search, by meaning as well as by words:

```sh
seek index -r talks                   # the index, in ./.seek
seek find what was said about prices  # 0:12:34  talks/lecture.mp3, best first
seek find --format json prices        # the same for a program
```

What to look at:

- [hear.list](hear.list): the recordings to transcribe, a path or a glob a
  line, with `#` to leave one out. `ai hear -r talks` does the same without a
  list.
- `-l` is the language spoken; without it whisper detects it. The summary is
  written in the language of `AI_OUT_LANG`, or of `-t`.
- `talks/lecture.srt` carries the times, which is why the chapters of the
  summary say where each starts, and why `seek find` answers with a moment
  and not with a file.
- Run `ai hear` and `seek index` again: what is there is skipped, so the same
  commands serve a directory that grows.
- The words of the query need not be in the recording, nor in its language:
  the vectors come from `ai embed`, which `seek` runs. With `SEEK_EMBED=` in
  the environment of `seek index`, the index is of words alone and needs no
  model.
