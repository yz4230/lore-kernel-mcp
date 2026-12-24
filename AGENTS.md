# Repository Guidelines

## Project Structure

This repository is a Go MCP server for searching and reading lore.kernel.org.

- `main.go` defines the MCP server, tool schemas, tool descriptions and HTTP transport.
- `format.go` renders threads and messages as Markdown and splits them into pages.
- `lore/client.go` contains the lore.kernel.org HTTP client.
- `lore/message.go` splits mboxrd streams and parses mail.
- `Dockerfile` and `mise-tasks/docker/` provide the container path.

Keep domain logic inside `lore/` unless it is MCP wiring or output formatting.

## Commands

- `go run .` starts the server on `:8080`, or `:$PORT` when set.
- `go test ./...`, `go vet ./...` and `go fmt ./...` before committing.
- `mise run docker:build` and `mise run docker:run` build and start the container.

## Conventions

- Keep JSON field names stable: they are the MCP tool contract.
- Wrap errors with context, e.g. `fmt.Errorf("decompress mbox: %w", err)`. Use `slog` for logging.
- Unit tests must not call lore.kernel.org; inject a transport as in `lore/client_test.go`.
- Never drop a message or cut text silently. Say in the output what is missing.
- Use only the mbox endpoints with an honest `User-Agent`. Do not work around the bot check on the HTML pages.
- Use Conventional Commit prefixes such as `feat:`, `fix:` and `chore:`.
