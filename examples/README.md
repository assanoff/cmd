# Examples

Small directories that run as they are. Each needs its command, `go install
github.com/assanoff/cmd/<name>@latest`; what else one needs is in its README.
Clone the repository, then run the commands in the directory of an example.

| Example | What it shows | Command |
|---|---|---|
| [mix](mix/) | tracks joined into one file with chapters, a square cover, a tracklist written into the audio | `media mix`, `media cover`, `media chapters` |
| [podcast](podcast/) | a library of two shows: feeds for a phone, pages with a player, the feeds on disk | `fm add`, `fm serve`, `fm gen` |
| [transcripts](transcripts/) | a recording of yours transcribed, summarized and searched by meaning | `ai hear`, `ai recap`, `seek find` |
| [go-audit](go-audit/) | a Go module with mistakes in it: the checks, the report, its scope | `go-audit` |
| [dupes](dupes/) | a tree with copies in it: the reports, marking, moving away and back | `dupes scan`, `dupes apply` |
| [reqlog](reqlog/) | what an integration sends, printed and kept in a file | `reqlog -o sent.jsonl` |

Start with `mix` and `podcast`. Both work on the tracks
[tracks.sh](tracks.sh) writes: tones made by ffmpeg, in place of the music a
repository cannot hold.

Git ignores what the examples write, so a run leaves the repository clean.
