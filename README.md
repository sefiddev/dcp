# Open Action Protocol

*Two-way actions over MCP.*

Most agent protocols are one-way: the AI asks and the business answers. Real commerce is a conversation:

- **The assistant asks the shop:** search books, put 3 in the cart, place the order.
- **The shop tells the assistant:** the payment went through, the order shipped, the price changed, «tell this customer their book is back».

Open Action does both, over the same protocol, with the same keys and the same post-quantum security.

```
        the assistant (agent)                         the shop (business)
   ┌──────────────────────────┐   tools/call    ┌──────────────────────────┐
   │ one signed document      │ ──────────────▶ │ one signed document      │
   │ keys + endpoint          │  products.search│ keys + endpoint          │
   │                          │  cart.add       │                          │
   │                          │  checkout.start │                          │
   │                          │ ◀────────────── │                          │
   │                          │   tools/call    │                          │
   │                          │  payment.result │                          │
   │                          │  notify         │                          │
   └──────────────────────────┘                 └──────────────────────────┘
        each side pins the other's key once; each direction has its own sealed session
```

- **Every party is both.** It publishes one signed document with its keys and its endpoint. It is pinned once, and the same key works whether it calls or is called (spec §3.1).
- **Built on MCP.** Open Action is an MCP 2026-07-28 extension (`io.github.sefiddev/open-action`), not a fork. The official MCP client can already search an Open Action shop's public tools.
- **Post-quantum first, never stuck.**
  - Identities are hybrid: Ed25519 + ML-DSA-65.
  - Sessions are hybrid: X25519 + ML-KEM-768, and every message is sealed with AES-256-GCM.
  - A party with only classic keys still connects, but a downgrade between two post-quantum parties is refused.
- **Made for scale.** A sealed call costs about 80 µs, and a change notice about 100 bytes. Knowledge has safe cache rules, and a change feed lets a party read 1,000 changes in one call.
- **Three SDKs, one wire.** Go, TypeScript and PHP all pass the same test vectors and talk to each other on the real wire. The PHP SDK runs WordPress and WooCommerce shops.

- **Spec:** [`spec/open-action-v1.md`](spec/open-action-v1.md).
- **Go SDK:** [`go/`](go). The module is `github.com/sefiddev/open-action-protocol/go`, standard library only.
  - `oacrypto`: keys, the handshake, sealing, canonical JSON.
  - `oa`: discovery, the envelope, cache, the feed, notices, the server and the client.
- **TypeScript SDK:** [`ts/`](ts). It runs on Bun or Node and uses `@noble/*`. It has a fetch-style endpoint and a client.
- **PHP SDK:** [`php/`](php). It runs on PHP 7.4 or later, with no framework, and has an endpoint and a client.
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

## Two ways, in the first implementations (rolling out)

- **The Sefid assistant** (agent, Go) calls an online bookshop (TypeScript) and WooCommerce shops (PHP, the `sefid-wp-kit` plugin) for search, carts, orders and the shop's own sign-in.
- **The shops** call the assistant's own endpoint for payment results, customer notices, product sync and order statuses.
- **The same documents and keys** are used in both directions.

## Checked against MCP

The official MCP TypeScript client (`@modelcontextprotocol/client` 2.4.0) connects to an Open Action business, lists its tools, calls a public one and gets the data, and is refused a private one without a session.

License: [Apache-2.0](LICENSE).
