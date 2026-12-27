# reqlog: what an integration sends

`reqlog` stands in for the service a webhook or an exchange sends to: it
answers every request the same way and prints what came in. It needs `reqlog`
and, to read the file, jq; the port 8099 must be free.

```sh
reqlog -o sent.jsonl      # http://127.0.0.1:8099, answers 200 {"ok":true}
```

In another terminal, the sender:

```sh
curl -H 'Content-Type: application/json' -H 'X-Signature: sha256=abc' \
  --data-binary @order.json http://127.0.0.1:8099/webhooks/orders
curl 'http://127.0.0.1:8099/health?probe=1'

jq -r -f orders.jq sent.jsonl   # the orders that came, a line for each
```

How the sender takes an error:

```sh
reqlog -s 500             # in the first terminal, after Ctrl+C
curl --retry 2 --retry-delay 1 --data-binary @order.json http://127.0.0.1:8099/webhooks/orders
```

What to look at:

- The first terminal: the method, the path, the headers and the body of each
  request, JSON indented. The path does not matter, so a sender keeps its URL
  and changes only the host.
- `sent.jsonl`: a JSON object a line for each request, appended to on a
  restart. The body is a string, kept as it was sent.
- [orders.jq](orders.jq) reads the bodies back. It drops a byte order mark
  first: a body that 1C writes starts with one.
- With `-s 500` the request comes three times: curl tries again twice.
- `reqlog` listens on this machine only; `-a :8099` opens it to the network.
