# The orders in the file reqlog -o writes, a line for each:
#
#	jq -r -f orders.jq sent.jsonl
#
# A body is kept as it was sent, so a byte order mark goes first.
select(.method == "POST")
| .url as $url
| .body | ltrimstr("\ufeff") | fromjson
| "\($url)  \(.event)  order \(.order.id)  \(.order.total) \(.order.currency)"
