// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

/*
Dupes finds duplicate files and directories.

Usage:

	dupes scan  [-ext list] [-min size] [-x names] [-j n] [-q] [-v] path...
	dupes files [-by hash|name|namesize] [-sort waste|size|count] [-ext list] [-min size]
	            [-n count] [-f text|csv|json] [-o file] [path...]
	dupes dirs  [-by content|name] [-similar share] [-min size]
	            [-n count] [-f text|csv|json] [-o file] [path...]
	dupes stats
	dupes web   [-http addr] [-n] [-rw]
	dupes forget path...
	dupes reset
	dupes mark  [-keep dir] [-dry-run] path...
	dupes unmark [-all] path...
	dupes apply [-dry-run] [-v]
	dupes history [-n count] [-f text|csv|json] [-o file]
	dupes restore number|path...
	dupes version

Every command takes -db, the database file. Only apply changes the disks,
and only by moving the files marked into a trash on their disk, which
restore moves them back from: dupes never deletes a file.

	dupes scan D:\ E:\Backup              # once, and again when the disks change
	dupes files                           # the ten groups that waste the most
	dupes files -n 100 -ext mp4,mkv       # the hundred among the videos
	dupes dirs                            # whole directories that are copies
	dupes dirs -by name -similar 0.9      # same-named ones that nearly are
	dupes files -n 0 -o dupes.csv         # all of it, for a spreadsheet
	dupes files -f json | jq ...          # or for a script

Reports go to standard output, progress and summaries to standard error.

The documentation is the page of dupes in the repository: scanning, the
reports of files and of directories, the browser, forgetting, cleaning up
and the limits. A directory that runs as it is lives in examples/dupes.

	https://github.com/assanoff/cmd/blob/master/docs/dupes.md
*/
package main
