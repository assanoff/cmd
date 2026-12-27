# cmd

Command-line programs: for recordings and podcasts, for Go code, for files
and for requests. Each directory is a standalone program with its own
`go.mod`, so installing one command never drags in another's dependencies.

| Command | What it does |
| ------- | ------------ |
| [ai](docs/ai.md) | Transcribe, read pictures, prompt, summarize and translate with models that run on this machine |
| [seek](docs/seek.md) | Find where something was said in audio and video, by meaning and by words |
| [media](docs/media.md) | Download sound and video, trim silence, square covers, join tracks with chapters, shrink videos |
| [fm](docs/fm.md) | Make, publish and play podcasts from directories of audio |
| [go-audit](docs/go-audit.md) | Run the Go linters and checkers over a module, keep and browse the reports |
| [dupes](docs/dupes.md) | Find duplicate files and directories across disks; move the extra copies aside, never delete |
| [reqlog](docs/reqlog.md) | An HTTP endpoint that answers every request and prints what came in |
| [prr](docs/prr.md) | Read GitLab merge requests and GitHub pull requests locally, review them with an agent |
| [rel](docs/rel.md) | Release a repository: suggest the next version, check the commit, tag it and push the tag |

## Install

```sh
go install github.com/assanoff/cmd/fm@latest    # any command, by its name
```

Go 1.27 or newer is required; `GOTOOLCHAIN=auto` fetches it for you. What a
command needs besides is on its page: ffmpeg for `media`, the models that
`ai stack install` downloads for `ai`.

## Quick start

The first four work on the same files, each leaving its result beside the
recording:

```sh
media fetch -d talks 'https://youtube.com/playlist?list=...'  # the sound of each video
ai hear -r talks                  # a transcript beside each
seek index -r talks               # an index of what was said
seek find talked about taxes      # 0:12:34  talks/episode.mp3, best first
fm serve .                        # a podcast of it: feeds, a player, the search
```

The others stand alone:

```sh
go-audit                          # every check over ./..., one report
dupes scan D:\ E:\Backup          # then dupes files, dupes dirs
reqlog                            # prints what is sent to http://127.0.0.1:8099
prr review https://github.com/owner/repo/pull/12
rel next                          # the version the commits call for
```

Every command prints its flags with `-h`.

## Where to go next

- [docs/](docs/): a page for each command, how the media commands fit
  together, the flags they share.
- [examples/](examples/): small directories that run as they are. Start with
  `mix` and `podcast`.
- `go doc github.com/assanoff/cmd/fm@latest`: the whole reference of a
  command, from anywhere.
- [docs/development.md](docs/development.md): building, testing and releasing
  the commands.

## License

MIT, see [LICENSE](LICENSE).
