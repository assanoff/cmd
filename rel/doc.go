// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Rel releases a repository: it works out the next version, checks that the
commit is fit to be released, and pushes an annotated tag. What is published
from the tag is up to CI. Rel builds no artifacts, keeps no changelog file and
makes no commits or branches; the tag is the only thing it creates or pushes,
and it never moves or deletes one.

Usage:

	rel [flags] version            print the latest released version
	rel [flags] changes            list the commits since the latest release
	rel [flags] next               print the version the changes call for
	rel [flags] check [vX.Y.Z]     run every check of a release, tag nothing
	rel [flags] auto               release the version next prints
	rel [flags] patch|minor|major  release the next step, chosen by hand
	rel [flags] release vX.Y.Z     release the version given
	rel [flags] init               write .rel.yaml: the defaults, with comments

Flags go before or after the command:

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

A repository of one module:

	rel changes
	rel next             # v0.5.0
	rel --dry-run auto
	rel auto

A repository of several modules, each with versions of its own:

	rel version                     # one line for each module
	rel --module radio changes
	rel --module radio patch        # tags radio/v0.2.1

The documentation is the page of rel in the repository: modules, how a
version is suggested, the checks of a release, the configuration in
.rel.yaml, the tag and the output.

	https://github.com/assanoff/cmd/blob/master/docs/rel.md
*/
package main
