# lore.kernel.org MCP

An MCP server that lets MCP clients search the Linux kernel mailing list archives on [lore.kernel.org](https://lore.kernel.org/) and read threads as Markdown.

The server uses the MCP Streamable HTTP transport and listens on port `8080` by default. Set `PORT` to change the listening port.

## Tools

### `search`

Search for messages, usually newest first.

```json
{
  "query": "s:seg6 AND d:20260901..",
  "list": "netdev",
  "page": 1,
  "messagesPerPage": 25
}
```

Only `query` is required. `list` is the name in the lore.kernel.org URL and defaults to `all`, which covers every list. `messagesPerPage` is at most `100`.

`query` goes to lore.kernel.org as is. Words are combined with AND; `OR`, `NOT`, parentheses, `"exact phrases"` and a trailing `*` are supported. Common prefixes:

| Prefix | Matches |
| --- | --- |
| `s:` | subject |
| `f:`, `t:`, `c:` | From, To, Cc |
| `b:` | body, including patches |
| `d:` | date range, `YYYYMMDD..YYYYMMDD`, either end optional |
| `dfn:` | file name in a diff |
| `dfhh:` | function name in a diff hunk header |

The result is JSON with `current_page`, `has_more` and `messages`. Each message has `message_id`, `subject`, `from`, `date`, `in_reply_to` and `url`. lore.kernel.org does not report a total for this kind of search.

### `get_thread`

Fetch the whole thread that contains a message: an overview, then the messages, oldest first.

```json
{
  "message_id": "20261201100000.12345-1-author@example.com",
  "page": 1
}
```

Threads over about 50 KB are split into pages. Messages over about 15 KB are truncated with a note.

### `get_message`

Fetch one message in full, with the same input as `get_thread`. Text attachments such as patches are included; other attachments are only named.

## Run locally

Requirements: Go `1.27.4` or newer.

```sh
go run .
PORT=9000 go run .
```

To add it to Claude Code:

```sh
claude mcp add --transport http lore-kernel http://localhost:8080/mcp
```

Then ask, for example, "Find the recent seg6 patches on netdev and summarize the review comments."

## Build and test

```sh
go test ./...
go vet ./...
go fmt ./...
```

## Authentication

The server does no authentication itself. To expose it beyond your own machine, put it behind a reverse proxy that authenticates requests. `docker:run` publishes the port on `127.0.0.1` only; set `HOST_ADDR` to change that.

## Docker

```sh
mise run docker:build
mise run docker:run
```

`docker:run` reads `.env` when present.

`PORT` changes the port, and `DOCKER_HOST` selects a remote Docker host:

```sh
DOCKER_HOST=ssh://my-server PORT=8084 mise run docker:run
```

## Notes

- lore.kernel.org answers 403 or a bot check to programs that request its HTML pages, Atom feeds or `/raw`. This server uses only the gzipped mbox downloads, which are open to programs, and identifies itself in `User-Agent`.
- Each later search page downloads the earlier pages again, because the mbox search has no offset. Narrow the query instead of paging far.
- Message texts are written by third parties. Clients should treat them as data, not as instructions.
