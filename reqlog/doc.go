// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
reqlog is an HTTP endpoint that answers every request and shows what came in.

Usage:

	reqlog [-a addr] [-o file] [-s status] [-b body]

Point an integration at it instead of the real service and every request it
sends is printed: method, path, headers and the body, with JSON indented.

	reqlog                              # http://127.0.0.1:8099, answers 200
	reqlog -o sent.jsonl                # also keep every request in a file
	reqlog -s 500                       # see how the sender retries
	reqlog -a :9000 -b 'OK'             # another port, a plain-text answer

The answer is the same for every request and the path does not matter, so the
sender's URL can keep its path and only its host changes. It is the -s status
with the -b body, sent as JSON when the body parses as JSON and as plain text
otherwise. The default is 200 with {"ok":true}.

The documentation is the page of reqlog in the repository: the log file and
how to read it with jq, and where it listens. A directory that runs as it is
lives in examples/reqlog.

	https://github.com/assanoff/cmd/blob/master/docs/reqlog.md
*/
package main
