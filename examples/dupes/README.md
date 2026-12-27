# dupes: a tree with copies in it

[tree](tree/) holds a few photos, text files here, their backup and a
download of one of them under another name. `dupes` finds the copies and
moves the extra ones aside; it never deletes. It needs `dupes` only.

```sh
export DUPES_DB=$PWD/dupes.db   # a database for the example, not yours

dupes scan tree                 # record the files, hash what may be copies
dupes files                     # the groups of copies, the largest waste first
dupes dirs                      # whole directories that are copies
dupes stats
```

Then the cleaning up, with the way back:

```sh
dupes mark -keep tree/photos tree/backup   # what of the backup the photos have
dupes apply -dry-run                       # what would move, and what stays
dupes apply                                # into tree/.dupes-trash
dupes history                              # what was moved, and where it is
dupes restore tree/backup                  # all of it back
```

What to look at:

- `dupes files` finds `downloads/beach (1).txt` although its name differs:
  files are compared by content. `tree/backup/packing.txt` has no copy, was
  never read and is in no report.
- `dupes dirs` names `photos` and `backup/photos` once, as a pair, and not
  their files one by one.
- `dupes mark` marks only in `tree/backup`, and only what has a copy in
  `tree/photos`: the last copy of a file is never marked.
- `dupes apply` moves, into a trash at the top of the scanned path, and
  `dupes restore` moves back. Empty the trash yourself, once you have looked
  into it.
- `dupes web` shows the same reports in a browser.
