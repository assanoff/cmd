# dupes

`dupes` finds duplicate files and whole duplicate directories across disks
and reports them. It deletes nothing. A scan records the files in a SQLite
database (`~/.local/share/dupes/dupes.db`, or `-db`), and the other commands
report from it, as often and as narrowly as needed:

```sh
go install github.com/assanoff/cmd/dupes@latest

dupes scan D:\ E:\Backup               # record, then hash what may be copies
dupes files                            # top 10 groups by space to reclaim
dupes files -n 100 -ext mp4,mkv -min 1G
dupes dirs                             # directories holding the same files
dupes dirs -by name -similar 0.9       # same-named ones that nearly do
dupes files -n 0 -o dupes.csv          # everything, as CSV; .json for JSON
dupes stats
dupes web                              # the same reports in a browser
dupes forget E:/                       # drop a disk from the database
dupes reset                            # delete the database, start over

dupes mark E:\old                      # mark what in E:\old has a copy elsewhere
dupes apply -dry-run                   # what would move, and what not and why
dupes apply                            # move it into E:\.dupes-trash
dupes history                          # what was moved; restore moves it back
dupes web -rw                          # mark and move in the browser
```

[examples/dupes](../examples/dupes/) is a small tree with copies in it to
scan.

## Scanning

A scan reads as little as it can: a file whose size is unique is never
opened, files of a shared size have their ends hashed first, and only those
whose ends match too are hashed whole. Scanning a path again reads only what
changed.

## Cleaning up

Cleaning up never deletes: `apply` moves each marked file into
`.dupes-trash` on its own disk, after reading it and the copy that stays
again, and `restore` moves it back.

## What counts as a copy

Files compare `-by hash`, `name` or `namesize`; directories `-by content` —
the same files below them, whatever the names inside — or `-by name`, the
same-named pairs that share most of what they hold.

Subcommands are
[google/subcommands](https://github.com/google/subcommands); SQLite is
modernc.org's CGo-free build. `go doc github.com/assanoff/cmd/dupes@latest`
has the rest.
