# Flags, operands and exit status

Flags follow POSIX utility syntax with GNU long names. A letter in this table
means the same thing in every tool and app:

| Flag | Meaning |
| ---- | ------- |
| `-h, --help` | help |
| `--version` | version |
| `-q, --quiet` | report errors only |
| `-n, --dry-run` | say what would be done, change nothing |
| `-f, --force` | do it again although the result is there |
| `-i, --in-place` | change the input itself instead of writing beside it |
| `-j, --jobs N` | work on N files at once |
| `-r, --recursive` | descend into directory arguments |
| `-o, --output FILE` | write the result to FILE |
| `-d, --output-dir DIR` | write the results below DIR |
| `-C DIR` | run as if started in DIR |
| `--files-from FILE` | read the input paths from FILE, `-` for standard input |
| `--format FMT` | output format; `-o` implies it from the extension |

A command's own letters are its own but never one of the above. In `ai`, `-m`
is the model, `-l` the input's language and `-t` the output's.

## Operands

The inputs are operands, not flags: files and directories as arguments, `-` for
standard input. A `--files-from` list has one path per line, relative to the
list's directory; `#` starts a comment and globs are expanded. Every command
that writes is idempotent: whatever is there and up to date is left alone.

## Output and exit status

Results go to standard output and progress to standard error. The exit status
is 0 on success, 1 on failure and 2 on a usage mistake; `ai` adds 3 for a model
stack that is not installed.

## Parsing

Flags are parsed with the standard library's `flag`: it does not group `-rn`,
and flags come before the operands, as POSIX has it. `ai`, with seven
subcommands and dozens of flags, uses go-flags instead; what that means on
Windows is in [ai.md](ai.md#flags-and-exit-status).
