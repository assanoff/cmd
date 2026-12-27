# Development

For contributors: how to build, test and release the commands.

Each directory with a `go.mod` is a command and its own module, so installing
one never drags in another's dependencies. The `Makefile` finds them: its
development targets take a `MOD=` selector and run over every command without
it. `make check` is the gate: `fmt-check`, `pl-check`, `vet`, `lint`, `test`.

```sh
make check              # all commands
make test MOD=fm        # just this one
make help               # the rest
```

`make eval SEEK_EVAL=~/Music/gta/radio` measures `seek`'s search on a real
archive: the queries of `seek/testdata/eval.txt`, each with what a passage
answering it says, against an index of that archive. It is what a change to
the search is judged by, so it runs before and after one, and no gate runs it.

## Documentation

`README.md` stays short: what the commands are, how to install one, and
links. The pages of `docs/` are the documentation, a page for a command
([README.md](README.md) is the index), and change with the behavior;
`examples/` holds small directories that run as they are. The `doc.go` of a
command stays short as well: what it does, its usage and the address of its
page.

## Versioning

Every command carries its own semver line, because they are released
independently: a fix in `fm` should not spend a version of `ai`. This is a
multi-module repository, so the tags carry the module directory as a prefix —
the only form `go install github.com/assanoff/cmd/fm@v0.1.0` can resolve:

```sh
git tag fm/v0.1.0
```

[`rel`](rel.md) does the tagging, and checks the version before it does; what it
verifies is in [`.rel.yaml`](../.rel.yaml). Each command reports the version it was
built from through `-version` (`go-audit version`), read out of the build info
Go stamps into a binary installed from a tag.

```sh
rel version                         # what every command is at
rel --module fm changes          # commits touching fm since its last tag
rel --module fm next             # the version those commits call for
rel --module fm auto             # tag that version and push it
rel --module fm patch            # the next patch, whatever the commits say
rel --module fm release v0.2.0
```

A release only goes out if the working tree is clean, the commit is on the
branch of the remote, the version is exactly one patch, minor, or major step
above that command's latest tag, something in that directory actually changed
since it (`--force` overrides), and the module builds and tests. `rel next` reads
the conventional commits — `feat:` is a minor step, a `!` marker or `BREAKING
CHANGE` is major, anything else a patch — and below v1 a breaking change becomes
a minor step instead. When there are only `chore`, `docs`, `test`, `ci` and
`style` commits, it calls for no release.

Going to v2 needs the module path to end in `/v2` first; `rel major` says so
rather than cutting a tag Go cannot resolve.

## The layout of ai

One binary, one module, and the implementation under `internal/`:

```
ai/
  main.go                 the parser and the dispatch table
  internal/
    cli/                  exit codes, progress, the batch driver, input and output
    llm/                  the Kronk engine — every text model goes through it
    asr/                  the Bucky engine — every speech model does
    config/               ~/.config/ai/config and the role table
    chunk/                token-aware splitting
    subs/                 SubRip and WebVTT
    walk/                 arguments to jobs, and where each result goes
    prompt/               prompt templates and the language table
    cmd/                  one package per subcommand: flags and control flow
      ask/  embed/  hear/  recap/  see/  tr/  stack/
```

This was five commands in five modules before (`ai-ask`, `ai-hear`, `ai-sum`,
`ai-tr`, `ai-stack`), each carrying its own copy of the config reader, the
model loader and the directory walker. The copies had drifted — the same role
resolved to different models depending on which command you asked — and a Kronk
bump meant editing five `go.mod` files that all installed into the same
`~/.kronk`. Sharing one set of packages is what that was for:
`internal/llm` is the only place this program runs a text model, and
`internal/asr` the only place it runs a speech model.

### Keeping the Kronk version in step

Kronk, its yzma binding and llama.cpp are a tested set, so they move together.
With one module that is now one command:

```sh
cd ai && go get github.com/ardanlabs/kronk@vX.Y.Z && go mod tidy
```

`ai --version` prints the Kronk version the binary was built against, and
`ai stack update` brings the native libraries to match it.
