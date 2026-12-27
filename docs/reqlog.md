# reqlog

`reqlog` stands in for a service an integration sends to: it answers every
request the same way and prints what came in — method, path, headers and the
body, with JSON indented. Point the sender's host at it and keep the path.

```sh
go install github.com/assanoff/cmd/reqlog@latest

reqlog                              # http://127.0.0.1:8099, answers 200 {"ok":true}
reqlog -o sent.jsonl                # also append every request as a JSON line
reqlog -s 500                       # answer with an error to see the retries
reqlog -a :9000 -b OK               # another port, a plain-text answer
```

[examples/reqlog](../examples/reqlog/) sends it an order and reads the file
back.

## Usage

```
reqlog [-a addr] [-o file] [-s status] [-b body]
```

The answer is the same for every request and the path does not matter, so the
sender's URL can keep its path and only its host changes. It is the `-s` status
with the `-b` body, sent as JSON when the body parses as JSON and as plain text
otherwise. The default is 200 with `{"ok":true}`.

## The log file

With `-o` every request is appended to the file as one JSON object per line:
its sequence number, time, remote address, method, host, URL, headers and the
body as a string. The file is opened for appending, so a restart continues it
rather than replacing it.

The body is kept as sent, byte order mark included, and a JSON body that 1C
writes usually starts with one. The terminal copy drops the mark before
indenting, since json.Indent refuses it; with jq, drop it yourself:

```sh
jq -r '.body | ltrimstr("\ufeff") | fromjson | .order_id' sent.jsonl
```

## Listening

The default address is the loopback interface. A sink that accepts anything
and answers 200 is not something to leave reachable from the network by
accident; pass `-a :8099` to listen on every interface.

Ctrl+C stops it after the requests in flight are answered.
