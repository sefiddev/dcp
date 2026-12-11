# DCP, the Duplex Commerce Protocol

**Commerce between AI agents and online stores, in both directions, with every message sealed by post-quantum cryptography.** An open extension of MCP, under Apache-2.0.

- **Both ways.** The agent calls the store, and the store calls the agent back, even an agent with no public address.
- **Sealed.** Beyond TLS, every message is encrypted and authenticated end to end, with keys from a hybrid X25519 + ML-KEM-768 handshake.
- **Post-quantum.** Hybrid key exchange and hybrid signatures (Ed25519 + ML-DSA-65). None of UCP, ACP or MCP names any.
- **Fast where it counts.** A session and the first call in one round trip; a retried order runs once; several dependent calls in one round trip; a signed receipt for every confirmed order.
- **Reaches every agent.** Through the [bridge](#reach-every-agent-from-one-dcp-store), one DCP store is also a UCP (REST, MCP and A2A), ACP and plain MCP store.
- **Three SDKs.** Go, TypeScript and PHP (WordPress and WooCommerce), all passing the same conformance vectors and tested against each other on the wire.

*Published as the «Open Action» draft on 2026-12-08 and completed as DCP on 2026-12-10; every identifier of the draft still works ([the name](#the-name)).*

## Contents

- [Where DCP is ahead](#where-dcp-is-ahead)
- [Where DCP is not ahead](#where-dcp-is-not-ahead)
- [Reach every agent from one DCP store](#reach-every-agent-from-one-dcp-store)
- [Measured](#measured)
- [How DCP works](#how-dcp-works)
- [Get started](#get-started)
- [What is here](#what-is-here)
- [Security and review](#security-and-review)
- [How it was measured](#how-it-was-measured)
- [The name](#the-name) · [Checks](#checks)

## Where DCP is ahead

Each row from the protocols' own published specs (UCP 2026-08-25, ACP 2026-04-17, MCP 2026-07-28) or from a test in this repository; «measured» rows link to the test.

| | DCP | [UCP](https://ucp.dev/latest/specification/overview/) | [ACP](https://github.com/agentic-commerce-protocol/agentic-commerce-protocol) | [MCP](https://modelcontextprotocol.io/specification/2026-07-28) |
|---|---|---|---|---|
| Post-quantum key exchange and signatures | **yes**: X25519 + ML-KEM-768, Ed25519 + ML-DSA-65 ([§4](spec/dcp-1.0.md)) | none named (ES256, ES384, EdDSA) | none named | none named |
| Messages encrypted beyond TLS | **yes**: every message, AES-256-GCM ([§4.5](spec/dcp-1.0.md)) | no: optional request signatures | no: an optional request signature | no |
| A middlebox that ends TLS ([measured](#what-a-middlebox-can-do)) | **can do 0 of 5 things** | 2 of 5 with signatures on, 4 without | 3 of 5 with its signature on, 4 without | 5 of 5 |
| The store calls the agent | **yes**: the same sealed tool calls, both ways ([§3.1](spec/dcp-1.0.md)) | order webhooks | order webhooks | notifications inside an open session |
| …when the agent has no public address | **yes**: `dcp/listen` ([§13.5](spec/dcp-1.0.md)) | no | no | while its session is open |
| An impostor store with a valid certificate is caught | **yes**: the store's key is pinned ([§3](spec/dcp-1.0.md)) | no | no | no |
| Forward secrecy of its own | **yes**: in the hello ([§13.1](spec/dcp-1.0.md)) | TLS's | TLS's | TLS's |
| Signed proof of what was agreed | **yes**: a post-quantum receipt on every confirmed action ([§13.4](spec/dcp-1.0.md)) | a classical response signature, recommended on `complete_checkout` | no | no |
| Several dependent calls in one round trip | **yes**: pipelines ([§13.3](spec/dcp-1.0.md)) | no | no | no (batching left in 2025-06-18) |
| The buyer's money stays out of the agent's hands | **yes**: the buyer pays on the store's own page | no: payment handlers, AP2 | no: delegated payment | no protocol for it |
| A retried write runs once | yes ([§13.2](spec/dcp-1.0.md)) | yes | yes | no |
| Product search in the protocol | yes ([§9](spec/dcp-1.0.md)) | yes | no: a product feed | no |

## Where DCP is not ahead

- **Raw speed.** With each protocol at its best, the whole way to ready-to-pay is one request for DCP, ACP and plain MCP. At 80 ms between agent and store, ACP and MCP finish in 81 ms and DCP in 93 ms: its answer carries the store's signed receipt. With no network delay, DCP is the slowest of the four (1.30 ms against 0.28 for ACP). [The tables](#speed).
- **The first contact** costs about 24 kB against 5 to 6 kB: two post-quantum keys and a hybrid signature. It is paid once per agent and store; then the session lasts a day and the document's hourly refresh is a 304 of about 0.3 kB.
- **Adoption.** UCP and ACP have the large platforms behind them. DCP runs in production between one agent (Sefid) and its stores.
- **Payment by the agent.** DCP has none, by design. A protocol that lets the agent pay can finish a purchase without the buyer opening a page.
- **Outside review.** None yet; [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md) says what a reviewer should check and what we tested ourselves.

## Reach every agent from one DCP store

The [bridge](bridge) is a DCP agent towards the store and a UCP, ACP and MCP server towards everyone else. A store that speaks DCP, in either profile (DCP's commerce profile or Sefid's store profile), answers all of these without a line of its own:

| Agents that speak | Find it at (under the bridge's address for the store) | What they get |
|---|---|---|
| UCP over REST | `/.well-known/ucp`, then `/ucp/v1/…` | catalog search, lookup and product; checkout sessions |
| UCP over MCP | `/ucp/mcp` | UCP's own tool names: `search_catalog`, `create_checkout`, … |
| UCP over A2A | `/.well-known/agent-card.json`, then `/a2a` | `message/send` with structured actions; the checkout in a `DataPart` |
| ACP | `/checkout_sessions` | checkout sessions, with ACP's bearer and `API-Version` |
| plain MCP | `/mcp` | `search_products`, `get_product`, `create_checkout`, `update_checkout`, `get_checkout` |
| every door at once | `/` | a list of all of the above |

A checkout ends where every protocol has a word for it: `requires_escalation` with a `continue_url`. On that short page the buyer types the sign-in code the store itself sends, and goes to the store's own payment page. Through the bridge an agent gets its own protocol's protection, not DCP's (the bridge is the TLS end of that side); the road from the bridge to the store stays sealed.

On a real store (Ketab-e Jam, 2026-12-11), every door passed: catalog, a checkout in one call, the buyer's page in Persian, cancel, no sign-in code sent and no order made ([`bridge/README.md`](bridge/README.md)).

## Measured

### Speed

One store (1,000 products, one Go process) behind each protocol; each protocol's server written from its own published spec, and each at the best its spec allows; the same machine, the same TLS 1.3, the same network for all. [How it was measured](#how-it-was-measured).

<!-- bench:start -->
**Round trip 80 ms between the agent and the store.** Each cell: median ms · requests · bytes both ways (TLS included). n = 500 per cell; p95, p99 and store CPU in [`bench/results/summary-rtt80ms-20261211-1844.md`](bench/results/summary-rtt80ms-20261211-1844.md).

| | DCP | UCP REST | UCP REST signed | UCP MCP binding | ACP | MCP (official Go SDK) |
|---|---|---|---|---|---|---|
| First call, cold: connect, discover, one product | 344.41 · 2 · 24.2 kB | 323.13 · 2 · 5.7 kB | 323.43 · 2 · 5.9 kB | 323.22 · 2 · 6.4 kB | 323.17 · 2 · 5.1 kB | 646.86 · 6 · 6.4 kB |
| Product lookup | 80.99 · 1 · 1.1 kB | 80.84 · 1 · 633 B | 81.14 · 1 · 734 B | 80.88 · 1 · 1.5 kB | n/a | 81.04 · 1 · 771 B |
| Create checkout, 2 lines | 81.04 · 1 · 914 B | 80.88 · 1 · 914 B | 81.19 · 1 · 1.0 kB | 80.97 · 1 · 2.0 kB | 80.89 · 1 · 1.0 kB | 81.14 · 1 · 1.1 kB |
| Set buyer and address | 87.61 · 1 · 6.4 kB | 80.89 · 1 · 1.2 kB | 81.22 · 1 · 1.3 kB | 80.96 · 1 · 2.4 kB | 80.92 · 1 · 1.2 kB | 81.15 · 1 · 1.3 kB |
| **Whole way to ready-to-pay** (2 lines, buyer, address) | 93.19 · 1 · 6.6 kB | 161.75 · 2 · 2.1 kB | 162.42 · 2 · 2.3 kB | 161.92 · 2 · 4.4 kB | 80.91 · 1 · 1.2 kB | 81.17 · 1 · 1.3 kB |
| Complete with payment | n/a | 80.89 · 1 · 1.2 kB | 81.23 · 1 · 1.3 kB | 80.96 · 1 · 2.3 kB | 80.91 · 1 · 1.3 kB | 81.10 · 1 · 1.1 kB |
| Order status | 81.02 · 1 · 1.4 kB | 80.79 · 1 · 799 B | 81.05 · 1 · 896 B | n/a | n/a | 81.12 · 1 · 1.0 kB |
| Store tells the agent (order update) | 80.87 | 80.88 | n/a | n/a | 80.64 | n/a |
| Store tells an agent that has no endpoint | 81.03 | n/a | n/a | n/a | n/a | n/a |

**No added delay (agent and store 0.04 ms apart).** Each cell: median ms · requests · bytes both ways (TLS included). n = 1000 per cell; p95, p99 and store CPU in [`bench/results/summary-rtt0ms-20261211-1959.md`](bench/results/summary-rtt0ms-20261211-1959.md).

| | DCP | UCP REST | UCP REST signed | UCP MCP binding | ACP | MCP (official Go SDK) |
|---|---|---|---|---|---|---|
| First call, cold: connect, discover, one product | 4.67 · 2 · 24.3 kB | 1.72 · 2 · 5.7 kB | 1.95 · 2 · 5.9 kB | 1.72 · 2 · 6.4 kB | 1.69 · 2 · 5.1 kB | 2.97 · 6 · 6.4 kB |
| Product lookup | 0.25 · 1 · 1.1 kB | 0.24 · 1 · 631 B | 0.45 · 1 · 729 B | 0.28 · 1 · 1.5 kB | n/a | 0.29 · 1 · 769 B |
| Create checkout, 2 lines | 0.27 · 1 · 911 B | 0.20 · 1 · 913 B | 0.45 · 1 · 1.0 kB | 0.30 · 1 · 2.0 kB | 0.24 · 1 · 1.0 kB | 0.47 · 1 · 1.1 kB |
| Set buyer and address | 1.19 · 1 · 6.4 kB | 0.25 · 1 · 1.2 kB | 0.53 · 1 · 1.3 kB | 0.33 · 1 · 2.4 kB | 0.28 · 1 · 1.2 kB | 0.48 · 1 · 1.3 kB |
| **Whole way to ready-to-pay** (2 lines, buyer, address) | 1.30 · 1 · 6.6 kB | 0.47 · 2 · 2.1 kB | 0.96 · 2 · 2.3 kB | 0.63 · 2 · 4.4 kB | 0.28 · 1 · 1.2 kB | 0.47 · 1 · 1.3 kB |
| Complete with payment | n/a | 0.23 · 1 · 1.2 kB | 0.52 · 1 · 1.3 kB | 0.30 · 1 · 2.3 kB | 0.29 · 1 · 1.3 kB | 0.45 · 1 · 1.1 kB |
| Order status | 0.25 · 1 · 1.4 kB | 0.17 · 1 · 803 B | 0.42 · 1 · 892 B | n/a | n/a | 0.44 · 1 · 1.0 kB |
| Store tells the agent (order update) | 0.15 | 0.34 | n/a | n/a | 0.09 | n/a |
| Store tells an agent that has no endpoint | 0.26 | n/a | n/a | n/a | n/a | n/a |

<!-- bench:end -->

**What the numbers say**

- **The whole way to ready-to-pay** (2 lines, the buyer, the address) is one request for DCP, ACP and plain MCP, and two for UCP (a strict UCP store also wants the shipping option chosen: a third). At 80 ms: ACP 81 ms, MCP 81, DCP 93, UCP 162.
- **Everything that is one request is about 81 ms for everyone** at 80 ms; the protocols' own costs nearly disappear into the network.
- **With no network delay, DCP is not the fastest at anything.** It encrypts and authenticates every message and signs a receipt; the others rely on TLS alone.
- **Where DCP pays, and for what:** the first call (24 kB, 21 ms more at 80 ms: post-quantum keys and a hybrid signature, once per agent and store) and «set buyer and address» (the store's signed receipt, 4.4 kB, about 7 ms at 80 ms).
- **Correction, 2026-12-11.** The first run (2026-12-10) gave ACP and plain MCP two requests where their specs allow one, and this page then said «93 ms against 162 ms for UCP, ACP and MCP». For ACP and MCP that was wrong. The tables above are the fair run; the first run's files stay in [`bench/results/`](bench/results).

### What a middlebox can do

A server between the agent and the store that ends TLS: a CDN the store uses, a company proxy, a hacked load balancer, anything holding a certificate the agent trusts. Four questions were asked of each protocol by real calls ([`bench/caps.go`](bench/caps.go), `./dcp-bench caps`); the same answers on macOS and Linux.

| | Reads the buyer's email and address | Changes the order (2 → 9) and the store accepts | Sends a captured «create checkout» again | The same, with a new Idempotency-Key | Sends the agent to another store unnoticed |
|---|---|---|---|---|---|
| UCP REST | **yes**: both in plain text | **yes**: the store made 9 | no: the same answer again (Idempotency-Key, HTTP 201) | **yes**: a second checkout (HTTP 201) | **yes**: it answered as the store |
| UCP REST signed (RFC 9421) | **yes**: both in plain text | no: refused (POST https://127.0.0.1:18542/ucp/v1/checkout-sessions: 400 {"code":"digest_misma…) | no: the same answer again (Idempotency-Key, HTTP 201) | no: refused (HTTP 401) | **yes**: it answered as the store |
| ACP | **yes**: both in plain text | **yes**: the store made 9 | no: the same answer again (Idempotency-Key, HTTP 201) | **yes**: a second checkout (HTTP 201) | **yes**: it answered as the store |
| ACP signed (its RECOMMENDED Signature and Timestamp) | **yes**: both in plain text | no: refused (POST https://127.0.0.1:18550/checkout_sessions: 401 {"code":"signature_invalid",…) | no: the same answer again (Idempotency-Key, HTTP 201) | **yes**: a second checkout (HTTP 201) | **yes**: it answered as the store |
| MCP (official Go SDK) | **yes**: both in plain text | **yes**: the store made 9 | **yes**: a second checkout (HTTP 200) | **yes**: a second checkout (HTTP 200) | **yes**: it answered as the store |
| DCP | no: sealed | no: refused (open action: -32012 hello refused) | no: refused, «message refused» (HTTP 200) | no: refused, «message refused» (HTTP 200) | no: open action: the business's key changed; confirm it in the panel |

- **Each protocol at the best its spec names.** UCP with and without its RFC 9421 signatures; ACP with and without its RECOMMENDED `Signature` and `Timestamp` (the algorithm is «out-of-band»; the bench takes HMAC-SHA256 over the timestamp and the canonical body, the strongest reading); MCP as its spec has it, with no idempotency. DCP's tampering is one flipped bit of its sealed body.
- **With an honest TLS path, all of them are safe from all four.** The table is about the case where TLS ends somewhere the agent does not control.
- **DCP's key pin is trust on first use:** a middlebox already there at the very first contact is pinned instead of the store. After that, a key change is taken only when signed by the pinned key or confirmed by the owner ([§3](spec/dcp-1.0.md)).
- **Not tested:** UCP's RECOMMENDED response signature on `complete_checkout`; its keys come from a profile fetched over the same path, so without a pin of its own it would not change the last column.

## How DCP works

Most agent protocols are one-way: the AI asks and the business answers. Commerce is a conversation.

```
        the assistant (agent)                         the store (business)
   ┌──────────────────────────┐   tools/call    ┌──────────────────────────┐
   │ one signed document      │ ──────────────▶ │ one signed document      │
   │ keys + endpoint          │  products.search│ keys + endpoint          │
   │                          │  cart.add       │                          │
   │                          │  checkout.start │                          │
   │                          │ ◀────────────── │                          │
   │                          │   tools/call    │                          │
   │                          │  payment.result │                          │
   │                          │  orders.update  │                          │
   └──────────────────────────┘                 └──────────────────────────┘
        each side pins the other's key once; each direction has its own sealed session
```

Six questions a careful reader asks of a store protocol, and DCP's answer to each ([§13](spec/dcp-1.0.md)):

| The question | DCP's answer |
|---|---|
| How many round trips until the first useful answer? | One: the first call rides inside the handshake (`dcp/hello`). |
| If the store's key leaks next year, can this year's traffic be read? | No: the store adds an ephemeral share, and both halves are hybrid post-quantum. |
| A checkout timed out and the agent retried. How many orders? | One: an idempotency key. |
| A purchase is several calls. Why several round trips? | It is not: a pipeline, where a later step reads an earlier one. |
| The agent and the store disagree about the order. Whose log is right? | Neither is needed: the store signed a receipt. |
| The agent is an app on a phone, with no public address. Can the store reach it? | Yes: it listens down its own session (`dcp/listen`). |

## Get started

**Look at a store from a terminal.**

```bash
cd go && go run ./cmd/dcp inspect https://your-store.example
```

It verifies the store's signed document, shows its keys and what it speaks, lists its public tools with their rules, and times each step. `dcp call <url> <tool> '<json>'` calls one public tool.

**Run a store.** Pick the SDK of your stack; each has a store (`Server`), an agent (`Client`) and the conformance tests:

| Stack | Where | Speaks |
|---|---|---|
| Go | [`go/`](go), standard library only | all of DCP |
| TypeScript (Bun or Node) | [`ts/`](ts), `@noble/*` | all of DCP |
| PHP 7.4+ (hybrid on 8.1+ with `paragonie/pqcrypto_compat`) | [`php/`](php); it runs WordPress and WooCommerce stores | all of DCP except `dcp/listen` (a PHP request cannot be held open), said in its capabilities |

**Answer every other protocol too:** put the [bridge](bridge) in front of the store.

## What is here

| | |
|---|---|
| [`spec/dcp-1.0.md`](spec/dcp-1.0.md) | the specification, version 1.0 |
| [`go/`](go) | Go SDK: `oacrypto` (keys, the handshakes, sealing, canonical JSON) and `oa` (discovery, the envelope, the change feed, notices, server and client, pipelines, receipts, listen); `cmd/dcp`, the terminal tool |
| [`ts/`](ts), [`php/`](php) | TypeScript and PHP SDKs |
| [`conformance/`](conformance) | vectors made by the Go SDK and passed by the other two; a TypeScript store and a PHP store driven by the Go client on the wire |
| [`bridge/`](bridge) | the bridge to UCP (REST, MCP, A2A), ACP and plain MCP |
| [`bench/`](bench) | the store, the six servers, the speed harness, the middlebox tests and the raw results |
| [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md) | the package for an outside review |

A store's discovery document carries an ETag in all three SDKs: an agent that has it gets a 304.

## Security and review

DCP has had no outside cryptographic review. [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md) lists what a reviewer should check (the hello's KEMTLS-style authentication, the hybrid combiner, the downgrade guard, canonical JSON across three SDKs), the questions we cannot answer alone, and what we tested: the hello and the base session against changed, stale, downgraded and foreign messages; 1.9 million fuzzed requests at a store's endpoint; the middlebox tests above. Until a reviewer signs off, every security claim here is «by our own tests».

## How it was measured

- **The store:** [`bench/store.go`](bench/store.go). 1,000 products from a fixed seed (`catalog.json` is written at each run), carts, checkouts and orders in memory. Every protocol's server calls the same functions.
- **The servers,** each from its spec, with the headers and rules the spec requires enforced, and each at the best its spec allows:
  - UCP REST and its MCP binding at 2026-08-25 ([`bench/srv_ucp.go`](bench/srv_ucp.go)): `UCP-Agent`, `Request-Id`, `Idempotency-Key` with the 409 rule, `Content-Digest`; «signed» adds RFC 9421 with ES256 on every request, verified by the store. A checkout is ready after its update (two requests).
  - ACP at 2026-04-17 ([`bench/srv_acp.go`](bench/srv_acp.go)): bearer token, `API-Version`, `Idempotency-Key`; its create takes the buyer and the fulfillment details, as its spec allows (one request).
  - MCP with the official Go SDK 1.9.1 ([`bench/srv_mcp.go`](bench/srv_mcp.go)), its defaults; its `create_checkout` tool takes the buyer and the address (one call; plain MCP's tools are the store's to design).
  - DCP with this repository's Go SDK ([`bench/srv_dcp.go`](bench/srv_dcp.go)), hybrid keys, `pq: required`, the customer's identity on every private call (by reference after the first, [§4.7.1](spec/dcp-1.0.md)). It sends a saved address's id where the others send the address text.
- **The network:** two Linux network namespaces joined by a veth pair, `netem` delay on both ends ([`bench/netns.sh`](bench/netns.sh)); TLS 1.3 with one certificate for every server; Go's `net/http` on both sides of every protocol.
- **Each cell:** warm-up runs first, then the timed runs, one after another on one connection. Wall time is taken around the whole client call; bytes are counted on the TCP connection, both directions, TLS included. «First call» opens a new connection every run.
- **Reproduce:** on a Linux machine with Go 1.27.5 or later, as root (for the namespaces): `cd bench && go build -o dcp-bench . && bash run.sh 40 500 50 && ./dcp-bench table -dir out`. The raw CSVs are in [`bench/results/`](bench/results).

**What it does not show**

- The UCP and ACP servers are ours, written from the specs; they are not Google's, Shopify's, OpenAI's or Stripe's code. A real store spends far longer in its database than any protocol spends on the wire.
- The store does no real work (no database, no payment), so the differences are the protocols' own costs. In production they are a small part of a request.
- One machine (6 cores, Linux, Go 1.27.4), one fair run per network condition. A pull request with another machine's numbers, or with a vendor's reference server in the harness, is welcome.
- Model time is not here. An agent that thinks for two seconds between calls hides every number above except the count of round trips.

## The name

The protocol was published as «Open Action» on 2026-12-08 and became DCP two days later. Its first identifiers (`io.github.sefiddev/open-action`, `/.well-known/open-action.json`, the `oa/…` methods) stay exactly as they were: that string is also the domain-separation context of every signature and of the base handshake, so renaming it would have broken every key already deployed. What DCP added is named `dcp/…`. A store built on the draft works with every DCP agent, unchanged. This repository was `sefiddev/open-action-protocol`; GitHub forwards the old address.

## Checks

```bash
cd go && go vet ./... && go test -race ./... && go test -tags interop ./oa
```

```bash
cd ts && bun install && bun test && bunx tsc --noEmit
```

```bash
cd php && composer install && php tests/vectors.php && php tests/client.php
```

```bash
cd bridge && go test -race ./...
```

License: [Apache-2.0](LICENSE).
