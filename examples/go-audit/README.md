# go-audit: a module with mistakes in it

A module of one package, [orders](orders/orders.go), with two mistakes left
in it and a third in its test. It needs `go-audit`, and
[staticcheck](https://staticcheck.dev) for the second line of the answer:
a check whose program is missing is skipped, and says what to install.

```sh
go-audit -only vet,staticcheck          # 3 findings, exit status 1
go-audit -only vet,staticcheck -tests   # and the one in orders_test.go
go-audit -only vet orders/orders.go     # the findings in this file
go-audit                                # every check of the config
```

Then the reports:

```sh
go-audit reports .    # those of this module, the newest first
go-audit show         # the newest as a page in the browser
```

What to look at:

- A line for each check: `found`, `ok` or `skipped`, the number of findings
  and the time. The exit status is 1 when something was found, so a script or
  a hook can stop on it.
- The report is in `~/.go-style/reports/example.com/shop/`, by the path of
  the module, and not in this directory: go-audit changes nothing here.
- Without `-tests` the finding in `orders_test.go` is counted in the note of
  the line, `1 in _test.go files`, and left out of the report.
- `go-audit show` links each `file:line` into the editor the config names;
  `go-audit config` shows that config and where it is.
