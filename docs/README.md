# cmd documentation

Command-line programs, each a standalone Go module: install one and the
others stay out of the way. A page for a command, then what they share.

| Page | What it covers |
|---|---|
| [ai.md](ai.md) | local language and speech models: `hear`, `ask`, `see`, `recap`, `tr`, `embed`, pipelines, batches, roles, `ai stack` |
| [seek.md](seek.md) | finding where something was said: the index, vectors, `find`, the JSON for programs, `serve` |
| [media.md](media.md) | ffmpeg and yt-dlp: `fetch`, `audio`, `trim`, `cover`, `mix`, `chapters`, `shrink` |
| [fm.md](fm.md) | podcasts from directories: shows, `serve`, `add`, `gen`, `init`, the pages, the search |
| [go-audit.md](go-audit.md) | the checks over a Go module, the scope of a report, the config, `reports`, `show`, `web` |
| [dupes.md](dupes.md) | duplicate files and directories: `scan`, the reports, `mark`, `apply`, `restore` |
| [reqlog.md](reqlog.md) | an HTTP endpoint that prints what an integration sends |
| [prr.md](prr.md) | merge and pull requests read and reviewed locally, the skill for an agent |
| [rel.md](rel.md) | releasing a repository: the next version, the checks, the tag, `.rel.yaml` |
| [platform.md](platform.md) | how `ai`, `seek`, `media` and `fm` fit together: tools, apps, the files between them |
| [flags.md](flags.md) | the flags that mean the same in every command, operands, output, exit status |
| [../examples/](../examples/) | small directories that run as they are |

Every command also documents itself: `<command> -h` prints the flags, and
`go doc github.com/assanoff/cmd/<command>@latest` the whole reference, from
anywhere.

For contributors: [development.md](development.md).
