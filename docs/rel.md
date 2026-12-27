# rel

`rel` releases a repository: it works out the next version, checks that the
commit is fit to be released, and pushes an annotated tag. What is published
from the tag is up to CI. It builds no artifacts, keeps no changelog file and
makes no commits or branches; the tag is the only thing it creates or pushes,
and it never moves or deletes one.

```sh
go install github.com/assanoff/cmd/rel@latest

rel changes            # the commits since the latest release
rel next               # the version they call for: v0.5.0
rel --dry-run auto     # every check, and what would be done
rel auto               # tag that version and push the tag
rel patch              # the next patch, whatever the commits say
rel release v0.6.0     # the version given
rel init               # .rel.yaml: the defaults, with comments
```

`rel check` runs every check of a release and tags nothing. `rel -h` prints
the flags, and `go doc github.com/assanoff/cmd/rel@latest` has the rest.

## Several modules

With a `go.mod` in the root, or with none at all, the repository is released
as a whole: the tag is `vX.Y.Z` and every commit counts. Otherwise each
directory of the root with a `go.mod` is a module with versions of its own;
its tag is `NAME/vX.Y.Z`, the form the go command resolves, and only the
commits that touch the directory count. `--module` says which:

```sh
rel version                 # one line for each module
rel --module fm changes
rel --module fm patch       # tags fm/v0.2.1
```

## The next version

Two sources say how large the step has to be, and the larger wins:

- `api` is gorelease: it compares the public Go API with that of the latest
  release. An incompatible change is a major step, or a minor one below v1; a
  compatible one is a minor step; anything else a patch.
- `commits` reads the conventional commits since the latest release: `feat:`
  is a minor step, a `!` after the type or a line that starts with `BREAKING
  CHANGE` is major, or minor below v1, and anything else a patch. Commits of
  the types `chore`, `docs`, `test`, `ci` and `style` call for no release.

A program has no public API, so there the commits decide.

## The checks

A release is refused unless all of these hold:

1. The working tree is clean.
2. HEAD is on the branch of the remote, as of the last fetch or push.
3. The version is `vX.Y.Z`, exactly one patch, minor or major step above the
   latest, and its tag does not exist. From v2 on the module path ends in
   `/vN`.
4. The tag does not exist on the remote either.
5. Something changed since the latest release.
6. The verification passes: the commands of the configuration, in order, then
   gorelease when `api` is among the sources.

`--force` skips the first and the fifth, and nothing else.

## .rel.yaml

The file in the root of the repository is optional; `rel init` writes one to
start from, which changes nothing until it is edited.

```yaml
verify:                  # default for a Go module: go vet ./... and
  - make lint            # go test -race ./...; otherwise nothing
suggest: [api, commits]  # the default; or one of them
message: "stend {version}"
released:                # printed after a release; default nothing
  - go install example.com/stend/cmd/stend@{version}
```

`verify` is run by sh before the tag is made, `message` is the first line of
the tag message, and `released` are lines printed once the tag is pushed. A
module of several may have a `.rel.yaml` in its directory; the keys set there
replace those of the root. The one of this repository is
[.rel.yaml](../.rel.yaml).
