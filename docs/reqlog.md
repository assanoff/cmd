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

It listens on the loopback interface unless `-a` says otherwise. The `-o` file
keeps each body exactly as sent, byte order mark included; `go doc
github.com/assanoff/cmd/reqlog@latest` shows how to read it with jq.

[examples/reqlog](../examples/reqlog/) sends it an order and reads the file
back.
