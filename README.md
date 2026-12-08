# Open Action Protocol

*Actions over MCP.*

Open Action lets AI agents act with businesses for people: search, cart, order, track, ask, all with the business's own rules. It also lets them read the business's knowledge with safe caching. It is an extension of MCP 2026-07-28 (`io.github.sefiddev/open-action`), not a fork. Its security is post-quantum first: hybrid Ed25519 + ML-DSA-65 identities, and hybrid X25519 + ML-KEM-768 sessions sealed with AES-256-GCM. A party with only classic keys still connects, but a downgrade is refused.

- **Spec:** [`spec/open-action-v1.md`](spec/open-action-v1.md).
- **Go SDK:** [`go/`](go). The module is `github.com/sefiddev/open-action-protocol/go`, standard library only.
  - `oacrypto`: keys, the handshake, sealing, canonical JSON.
  - `oa`: discovery, the envelope, cache, the feed, notices, the server and the client.
- **TypeScript SDK:** [`ts/`](ts). It runs on Bun or Node, uses `@noble/*`, and offers a fetch-style business endpoint.
- **PHP SDK:** [`php/`](php). It runs on PHP 7.4 or later, with no framework, as a business endpoint.
  - It is classic on any PHP.
  - It is hybrid on PHP 8.1 or later with `paragonie/pqcrypto_compat`.
  - A WordPress or WooCommerce plugin copies it in with `scripts/vendor-php.sh`.
- **Conformance:** [`conformance/`](conformance).
  - Vectors are made by the Go SDK and passed by the TypeScript and PHP SDKs.
  - A TypeScript business and a PHP business are each driven by the Go client on the real wire.
  - A TypeScript business is driven by the Go client on the real wire.

## Checks

```bash
cd go && go vet ./... && go test -race ./... && go test -tags interop ./oa
```

```bash
cd ts && bun install && bun test && bunx tsc --noEmit
```

```bash
cd php && composer install && php tests/vectors.php
```

```bash
cd go && go run ./cmd/oa-vectors   # remake conformance/vectors.json
```

## Checked against MCP

The official MCP TypeScript client (`@modelcontextprotocol/client` 2.4.0) connects to an Open Action business, lists its tools, calls a public one and gets the data, and is refused a private one without a session.

License: [Apache-2.0](LICENSE).
