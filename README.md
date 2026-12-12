# DCP, the Duplex Commerce Protocol

**Commerce between AI agents and online stores, in both directions, with every message sealed by post-quantum cryptography.** An open extension of MCP, under Apache-2.0.

- **Both ways.** The agent calls the store, and the store calls the agent back, even an agent with no public address.
- **Sealed.** Beyond TLS, every message is encrypted and authenticated end to end, with keys from a hybrid X25519 + ML-KEM-768 handshake.
- **Post-quantum.** Hybrid key exchange and hybrid signatures (Ed25519 + ML-DSA-65). None of UCP, ACP or MCP names any.
- **Light on a small host.** On a real WooCommerce store with one vCPU, a sealed DCP read costs the host what a plain JSON read costs (59 ms, against 59 to 61 for UCP and MCP: WordPress itself is most of it), and a day of a million store operations is the lightest of the four: 16.2 CPU hours, against 16.6 for UCP and 23.3 for MCP. [Measured](#lightness-on-a-cheap-woocommerce-host).
- **Built for many calls.** A session and the first call in one round trip; a retried order runs once; several dependent calls in one round trip; a signed receipt for every confirmed order.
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
| A day of a million store operations on a one-vCPU WooCommerce host ([measured](#lightness-on-a-cheap-woocommerce-host)) | **16.2 CPU hours, 4.8 GB** | 16.6 h, 4.8 GB; signed: 16.7 h, 5.1 GB | not comparable: its catalog is a feed outside the protocol | 23.3 h, 8.3 GB: a session opened per conversation |
| Store operations one vCPU answers in a day ([measured](#lightness-on-a-cheap-woocommerce-host)) | **414 thousand** | 404 thousand; signed: 403 thousand | not comparable | 288 thousand |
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

- **A confirmed order costs the host more.** The store signs a post-quantum receipt for every order the buyer said yes to: a checkout made ready to pay is 117 ms of the host's CPU, against 75 to 77 for ACP and MCP (UCP takes 131 over its two requests). At 2% of a day's work it is under 0.3 CPU hours in a million operations.
- **The first contact** costs 21.6 kB against 2.8 to 4.9 kB, and 125 ms of the host against 106 for UCP: two post-quantum keys and a hybrid handshake, once per agent and store a day. The document's hourly refresh is a 304 of 737 bytes.
- **Rows kept.** 59 thousand rows at the end of a day of a million operations (one replay window's nonces, a day of keyed answers); UCP keeps 80 thousand, plain MCP none, because it has neither replay protection nor idempotency.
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

### Lightness on a cheap WooCommerce host

DCP's aim is a protocol a small shop's host can carry at millions of requests a day, not speed. The test is what each request really costs such a host, and from that, a day of a million: a real WordPress 7.2 and WooCommerce 11.3.2 on PHP 8.5-FPM with **one vCPU and 512 MB**, MariaDB 11.8 on 256 MB, 200 products. DCP goes through the Sefid WooCommerce plugin (3.8.0); UCP, ACP and MCP through small WordPress doors over the very same store functions, each at the best its spec allows. Each request's own CPU is read inside PHP, its bytes on the wire (HTTP headers included, no TLS: TLS costs every protocol the same). 200 runs per cell, 60 for a first contact; 0 failed. [How it was measured](#how-it-was-measured).

**One request.** Each cell: the host's CPU · bytes both ways.

| | DCP | UCP REST | UCP REST signed (RFC 9421) | ACP | ACP signed | MCP |
|---|---|---|---|---|---|---|
| First contact: the document, then one product | 125.5 ms · 21.6 kB | 106.1 ms · 2.8 kB | as UCP REST | n/a | n/a | 159.3 ms · 4.9 kB (3 requests) |
| Hourly refresh of the document | 67.0 ms · 737 B (a 304) | 52.8 ms · 1.2 kB | as UCP REST | n/a | n/a | n/a |
| Catalog search, 10 products | 59.1 ms · 7.7 kB | 60.7 ms · 8.5 kB | 60.5 ms · 8.8 kB | n/a (a feed) | n/a | 59.3 ms · 13.9 kB |
| One product | 53.8 ms · 2.1 kB | 56.5 ms · 1.7 kB | 55.0 ms · 2.0 kB | n/a | n/a | 55.4 ms · 2.3 kB |
| Order status | 55.7 ms · 1.9 kB | 55.8 ms · 1.1 kB | 56.6 ms · 1.3 kB | n/a | n/a | 56.5 ms · 1.7 kB |
| A checkout ready to pay (2 lines, buyer, address) | 117.5 ms · 7.3 kB | 130.9 ms · 3.7 kB (2 requests) | 134.7 ms · 4.4 kB (2 requests) | 76.9 ms · 2.1 kB | 77.0 ms · 2.2 kB | 74.6 ms · 2.7 kB |

About 52 ms of every request, whatever the protocol, is WordPress and WooCommerce starting. DCP's sealing, hybrid session and identity add nothing measurable to a read; its post-quantum receipt adds about 43 ms to a confirmed order.

**A day.** The work is store operations by agents in the mix Sefid's agent really asked of a WooCommerce-sized shop over two days (48% catalog search, 12% one product, 38% order status, 2% a checkout); 100 agent identities a day, each opening one DCP session and refreshing the document hourly; 4 operations per conversation (a plain MCP client opens a session for each); the host sized for a peak hour 2.5 times the average, at 70% of its CPU.

| A day of a million store operations | HTTP requests | CPU hours | Bandwidth | vCPUs at the peak hour | Rows kept at the day's end |
|---|---|---|---|---|---|
| DCP | 1.00 million | **16.2** | **4.8 GB** | **2.5** | 59 thousand |
| UCP REST | 1.02 million | 16.6 | 4.8 GB | 2.5 | 80 thousand |
| UCP REST signed | 1.02 million | 16.7 | 5.1 GB | 2.5 | 80 thousand |
| MCP | 1.50 million | 23.3 | 8.3 GB | 3.5 | 0 |

At ten million a day: DCP 24.2 vCPUs at the peak hour, UCP 24.7, UCP signed 24.8, MCP 34.8. One vCPU answers 414 thousand store operations a day with DCP, 404 thousand with UCP, 403 thousand with UCP signed, 288 thousand with MCP. ACP is left out of the day: its catalog is a product feed outside the protocol.

**What made it light (2026-12-12, the same host and day).** The first run found DCP the heaviest but one. Four changes, in all three SDKs where they apply and in plugin 3.8.0:

| A day of a million | Plugin 3.7.0 | The key made only when signing, no text copy when sealed | 3.8.0: also identity by reference, nonces in their own table |
|---|---|---|---|
| CPU hours | 21.0 | 17.7 | **16.2** |
| Bandwidth | 10.0 GB | 6.6 GB | **4.8 GB** |
| Rows kept | 2.04 million | 2.04 million | **59 thousand** |
| Catalog search | 71.8 ms · 14.3 kB | 58.4 ms · 7.7 kB | 59.1 ms · 7.7 kB |

1. **The post-quantum signing key** (ML-DSA-65) was made from its seed on every request, about 10 ms of pure PHP on that vCPU; now only when something is signed.
2. **A sealed answer carried its data twice,** as JSON text for plain MCP clients and as structure; only a DCP client reads a sealed answer, so the text copy is gone ([§6.1](spec/dcp-1.0.md)).
3. **The buyer's signed identity was verified on every call** by the PHP SDK; now once, then by reference ([§4.7.1](spec/dcp-1.0.md)), as the Go SDK already did.
4. **Each sealed message's nonce was two rows in WordPress's options table,** kept until WordPress's daily clean-up: two million rows a day at a million requests, on the table every page reads. Now one 20-byte row in its own table, swept after its 11-minute window.

The three runs: [`bench/results/light-20261212-0716-plugin-3.7.0.md`](bench/results/light-20261212-0716-plugin-3.7.0.md), [`…-0723-lazy-key-no-text-copy.md`](bench/results/light-20261212-0723-lazy-key-no-text-copy.md), [`…-0734-plugin-3.8.0.md`](bench/results/light-20261212-0734-plugin-3.8.0.md), each beside its raw numbers.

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
| [`bench/`](bench) | the lightness test on a real WooCommerce host (`light/`), the middlebox tests, the servers they use and the raw results |
| [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md) | the package for an outside review |

A store's discovery document carries an ETag in all three SDKs: an agent that has it gets a 304.

## Security and review

DCP has had no outside cryptographic review. [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md) lists what a reviewer should check (the hello's KEMTLS-style authentication, the hybrid combiner, the downgrade guard, canonical JSON across three SDKs), the questions we cannot answer alone, and what we tested: the hello and the base session against changed, stale, downgraded and foreign messages; 1.9 million fuzzed requests at a store's endpoint; the middlebox tests above. Until a reviewer signs off, every security claim here is «by our own tests».

## How it was measured

**Lightness** ([`bench/light.go`](bench/light.go), [`bench/light/`](bench/light))

- **The host:** [`bench/light/setup.sh`](bench/light/setup.sh) builds it on any Linux box with Docker: WordPress (latest) and WooCommerce (latest stable) on PHP-FPM limited to one vCPU and 512 MB, MariaDB on 256 MB, nginx in front, opcache on, 200 products and one customer with a saved address.
- **The doors:** DCP is the Sefid WooCommerce plugin's own endpoint, sessions and all. UCP REST (with and without RFC 9421 ES256 signatures verified by the store), ACP (bearer, `API-Version`, `Idempotency-Key`; signed: HMAC over the timestamp and the canonical body, its strongest reading) and plain MCP (stateless JSON-RPC) are [`bench/light/dcp-light-doors.php`](bench/light/dcp-light-doors.php), a must-use plugin over the very same store functions; each returns its protocol's own shapes built from the same rows, keeps what its spec says to keep (idempotent answers), and does the same store work for a checkout (the cart emptied, two lines, the order from the saved address).
- **The cost of a request** is read inside PHP by [`bench/light/light-prepend.php`](bench/light/light-prepend.php) (PHP's `auto_prepend_file`): `getrusage` at the start and at shutdown, so a long-lived PHP-FPM worker's earlier requests are not counted; also peak memory and database queries. Bytes are counted on the driver's TCP connection, both ways.
- **The driver,** `dcp-bench light`, runs every request type 200 times (first contacts 60, each a new agent) after 20 warm-up requests, one after another, on the same box; the DCP client is this repository's Go SDK.
- **The day** is built from the medians by `lightReport` ([`bench/light_model.go`](bench/light_model.go)); its assumptions are written above the table and in the code. `dcp-bench light-report <raw.json>` makes the report again from a run's raw file.
- **What it does not show:** a host with a page cache or a persistent object cache in front of WordPress changes every column alike; the UCP, ACP and MCP doors are ours, written from their specs, not Google's, Shopify's, OpenAI's or Stripe's code; one machine (the EU test box, 6 cores, the PHP container held to one).
- **Speed is not compared any more** (2026-12-12): a post-quantum protocol is not meant to be faster, and DCP's aim is lightness. The speed runs of 2026-12-10 and 2026-12-11 stay in [`bench/results/`](bench/results); the first had given ACP and plain MCP two requests where their specs allow one, and this page then said «93 ms against 162 ms for UCP, ACP and MCP», which was wrong for ACP and MCP.

**The middlebox** ([`bench/caps.go`](bench/caps.go), `./dcp-bench caps`): the servers of [`bench/srv_ucp.go`](bench/srv_ucp.go), [`bench/srv_acp.go`](bench/srv_acp.go), [`bench/srv_mcp.go`](bench/srv_mcp.go) (the official Go SDK 1.9.1) and [`bench/srv_dcp.go`](bench/srv_dcp.go), each at the best its spec allows, over TLS 1.3 with a server that ends TLS between the agent and the store; the same answers on macOS and Linux.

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
