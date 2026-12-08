# Open Action conformance

- `vectors.json`: made by the Go SDK (`go run ./cmd/oa-vectors` from `go/`); every SDK must read the same keys from the same seeds, verify the signatures, accept the handshake with the same session id, and open the sealed message.
- `ts-server.ts`: an Open Action business made with the TypeScript SDK; `go test -tags interop ./oa` in `go/` starts it with Bun and talks to it with the Go client, so the two SDKs are checked against each other on the real wire.
- `php-server.php`: the same with the PHP SDK, under PHP's built-in server; `go test -tags interop ./oa` drives it too.
