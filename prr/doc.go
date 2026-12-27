// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Prr reads and reviews GitLab merge requests and GitHub pull requests on the
local machine: read renders their Markdown in a browser, review hands them
to review (rsc.io/cmd/review), and an agent answers questions in the
threads of that review.

Usage:

	prr read [-a addr] [-n] pr...
	prr review [-n] pr...
	prr wait [pr]
	prr post [-y] [pr]
	prr rm [-forget] pr...
	prr skill [-install]

A pr is the URL of a merge or pull request,

	https://git.example.com/group/project/-/merge_requests/77
	https://github.com/owner/repo/pull/12

or its number, 77, !77 or #77, in the repository of the current directory,
whose origin names the host. Which kind a URL is comes from its path, so
self-hosted GitLab and GitHub Enterprise work too. The APIs are reached
through glab and gh, which keep the credentials; gh without a login still
reads public pull requests on github.com.

The documentation is the page of prr in the repository: the clones, reading,
reviewing, talking to the agent, posting and the skill.

	https://github.com/assanoff/cmd/blob/master/docs/prr.md
*/
package main
