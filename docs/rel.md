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

`rel check` runs every check of a release and tags nothing, and `rel -h`
prints the flags.

## Usage

```
rel [flags] version            print the latest released version
rel [flags] changes            list the commits since the latest release
rel [flags] next               print the version the changes call for
rel [flags] check [vX.Y.Z]     run every check of a release, tag nothing
rel [flags] auto               release the version next prints
rel [flags] patch|minor|major  release the next step, chosen by hand
rel [flags] release vX.Y.Z     release the version given
rel [flags] init               write .rel.yaml: the defaults, with comments
```

Flags go before or after the command:

```
-C DIR          run as if started in DIR (default: the current directory);
                the root of the repository is found from it
--module NAME   the module to work on, in a repository of several
--dry-run       check, then print what would be done; run no verification,
                create no tag, push nothing
--force         release from a dirty working tree, or with no changes
                since the latest release
--remote NAME   the remote to release to (default origin)
--branch NAME   the branch releases are cut from (default: the default
                branch of the remote, else master, else main)
```

A repository of one module:

```sh
rel changes
rel next             # v0.5.0
rel --dry-run auto
rel auto
```

A repository of several modules, each with versions of its own:

```sh
rel version                     # one line for each module
rel --module radio changes
rel --module radio patch        # tags radio/v0.2.1
```

## Modules

With a `go.mod` in the root, or with none at all, the repository is released as
a whole: the tag is vX.Y.Z and every commit counts. Otherwise each directory
of the root with a `go.mod` is a module; its tag is NAME/vX.Y.Z, the form the go
command resolves, and only the commits that touch the directory count. When
there are several, `--module` says which; version alone does without it and
prints them all. `--module` also picks a nested module beside one in the root.

The latest version is the highest tag of the form vX.Y.Z. Prereleases and
other tags are ignored.

## Suggesting a version

Two sources say how large the step has to be. The configuration names one or
both; with both, the default, the larger step wins.

api is gorelease, run at a pinned version with go run: it compares the public
Go API with that of the latest release and has the last word on compatibility.
An incompatible change is a major step, or a minor one below v1, whatever the
commit messages say. A compatible change, and a new or upgraded requirement in
`go.mod`, is a minor step; anything else is a patch. A module path that already
ends in a newer `/vN` is a major step too. gorelease reads the working copy, so
with this source next refuses a dirty tree unless `--force` is given.

commits reads the conventional commits since the latest release. Beside api it
can only raise the step: that is how a feature counts in a program, which has
no public API. A ! after the type, or a line that starts with BREAKING CHANGE,
is a breaking change, a major step or a minor one below v1; feat is a minor
step; a commit of another type, or without one, is a patch. Types may be of
either case and have a scope. Each line of the body counts as well as the
subject, so a squashed commit that lists what it holds counts for all of it.

Commits of the types chore, docs, test, ci and style call for no release. When
there are no others and api reports no change, next prints the current
version and says so on standard error, and auto stops, with `--force` too; rel
patch releases anyway. Without any commits next prints, for example,
`v0.4.0 (no changes)`. With api alone neither holds: the commits are not
looked at, and next prints what gorelease says, at least a patch.

The commits decide, and rel says so on standard error, when there is no API to
compare, as in a module of programs and internal packages only, or when
gorelease cannot be started, as without a network. When all the public packages
were removed that is an incompatible change still. When gorelease starts and
fails, as on a package that does not compile, rel stops and names the command.

With api among the sources gorelease also validates the version of every
release, one chosen by hand included, after the commands of the verification: a
patch that adds to the API of a v1 module is refused. Diagnostics that do not
concern the version, as on `go.sum`, are printed and stop nothing. The
validation is left out for a module without public packages. A release
gorelease cannot validate is refused; where it cannot work at all, configure
suggest: [commits].

Before the first release the suggestion is v0.1.0; `rel patch` then releases
v0.0.1, `rel minor` v0.1.0 and `rel major` v1.0.0.

## Checks

A release is refused unless all of these hold, checked in this order:

1. The working tree is clean. `--force` skips this, with a warning: the tag
   points at HEAD, not at the uncommitted changes, while the verification
   runs on the dirty tree.
2. HEAD is on the branch of the remote, as of the last fetch or push; rel
   does not fetch.
3. The version is vX.Y.Z, exactly one patch, minor or major step above the
   latest. The first release may have any version. The tag does not exist,
   and from v2 on the module path ends in `/vN`.
4. The tag does not exist on the remote either. A remote that cannot be
   reached stops the release.
5. Something changed since the latest release. `--force` skips this; name the
   step then, as auto has nothing to go by.
6. The verification passes: the commands of the configuration, in order, up
   to the first that fails, then gorelease as above. A tree that was clean
   must be clean after them, so a command that generates code checks that
   what is committed is current.

`--force` skips nothing else.

## Configuration

The file `.rel.yaml` in the root of the repository is optional. `rel init` writes
one to start from: every key with its default and a comment on what it is
for, and the other choices as comments to uncomment, so the file changes
nothing until it is edited. With `--module` it is the file of that module; in a
repository of several modules without `--module`, the file of the root. A file
that exists is left alone, and `--dry-run` prints the text instead of writing
it. By hand the file looks like this:

```yaml
verify:                  # default for a Go module: go vet ./... and
  - make generate-templ  # go test -race ./...; otherwise nothing
  - make lint
suggest: [api, commits]  # the default; or one of them
message: "stend {version}"
released:                # printed after a release; default nothing
  - image ghcr.io/example/stend:{number}
  - go install example.com/stend/cmd/stend@{version}
```

The commands of verify are run by sh, in the root of the repository or, for a
module of several, in the directory of the module; an empty list, [], runs
none. message is the first line of the tag message, by default the name of the
module or repository and the version. released are lines printed once the tag
is pushed: where to watch what it publishes, how to install the version. In
message and released `{version}` is v1.2.3 and `{number}` is 1.2.3; in released
`{module}` is the name of the module, for the file of the root of several. Any
other key is an error.

A module of several may have a `.rel.yaml` in its directory; the keys set there
replace those of the root.

The one of this repository is [.rel.yaml](../.rel.yaml).

A library that goes by its API alone, as a whole file:

```yaml
verify:
  - go build ./...
  - go test -short ./...
suggest: [api]
message: "Release {version}"
```

## The tag

The message of the tag is the line above, then the subjects of the commits
since the latest release under Breaking changes, Features, Fixes and Other
changes. A first release has only the line.

When the push fails the tag stays in the local repository, and rel prints the
command that pushes it.

## Output

Results go to standard output: version and next print the bare version, for
scripts to read. Progress, warnings and the output of the
verification go to standard error. The exit status is 0 on success, 1 when a
check or a command failed and 2 when rel was called wrongly.
