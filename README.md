# DCP, the Duplex Commerce Protocol

**Version 1.0.** Two-way commerce between AI agents and stores, over MCP, sealed with post-quantum cryptography.

*Published as the «Open Action» draft on 2026-12-08; renamed and completed as DCP 1.0 on 2026-12-10. Every identifier of the draft still works ([why](#the-name)).*

## Measured against the other agentic-commerce protocols

One store (1,000 products, one Go process) behind each protocol; each protocol's server written from its own published spec; the same machine, the same TLS 1.3, the same network for all. The agent and the store sit in two network namespaces, with a set delay on the link between them. [How it was measured, and what it does not show](#how-it-was-measured).

<!-- bench:start -->
**Round trip 80 ms between the agent and the store.** Each cell: median ms · requests · bytes both ways (TLS included). n = 500 per cell; p95, p99 and store CPU in [`bench/results/summary-rtt80ms-20261210-1836.md`](bench/results/summary-rtt80ms-20261210-1836.md).

| | DCP 1.0 | UCP REST | UCP REST signed | UCP MCP binding | ACP | MCP (official Go SDK) |
|---|---|---|---|---|---|---|
| First call, cold: connect, discover, one product | 343.02 · 2 · 24.2 kB | 323.18 · 2 · 5.7 kB | 323.43 · 2 · 5.9 kB | 323.25 · 2 · 6.4 kB | 323.20 · 2 · 5.1 kB | 646.93 · 6 · 6.4 kB |
| Product lookup | 80.98 · 1 · 1.1 kB | 80.82 · 1 · 633 B | 81.15 · 1 · 734 B | 80.92 · 1 · 1.5 kB | n/a | 81.03 · 1 · 771 B |
| Create checkout, 2 lines | 81.01 · 1 · 910 B | 80.94 · 1 · 914 B | 81.23 · 1 · 1.0 kB | 80.98 · 1 · 2.0 kB | 80.90 · 1 · 1.0 kB | 81.15 · 1 · 1.1 kB |
| Set buyer and address | 87.42 · 1 · 6.4 kB | 80.90 · 1 · 1.2 kB | 81.20 · 1 · 1.3 kB | 80.95 · 1 · 2.4 kB | 80.91 · 1 · 1.2 kB | 81.16 · 1 · 1.3 kB |
| **Whole way to ready-to-pay** (2 lines, buyer, address) | 93.05 · 1 · 6.6 kB | 161.78 · 2 · 2.1 kB | 162.44 · 2 · 2.3 kB | 161.96 · 2 · 4.4 kB | 161.85 · 2 · 2.3 kB | 162.28 · 2 · 2.3 kB |
| Complete with payment | n/a | 80.89 · 1 · 1.2 kB | 81.25 · 1 · 1.3 kB | 80.96 · 1 · 2.3 kB | 80.94 · 1 · 1.3 kB | 81.14 · 1 · 1.1 kB |
| Order status | 81.00 · 1 · 1.4 kB | 80.80 · 1 · 799 B | 81.08 · 1 · 896 B | n/a | n/a | 81.09 · 1 · 1.0 kB |
| Store tells the agent (order update) | 80.85 | 80.89 | n/a | n/a | 80.65 | n/a |
| Store tells an agent that has no endpoint | 81.02 | n/a | n/a | n/a | n/a | n/a |

**No added delay (agent and store 0.04 ms apart).** Each cell: median ms · requests · bytes both ways (TLS included). n = 1000 per cell; p95, p99 and store CPU in [`bench/results/summary-rtt0ms-20261210-1747.md`](bench/results/summary-rtt0ms-20261210-1747.md).

| | DCP 1.0 | UCP REST | UCP REST signed | UCP MCP binding | ACP | MCP (official Go SDK) |
|---|---|---|---|---|---|---|
| First call, cold: connect, discover, one product | 4.79 · 2 · 24.3 kB | 1.74 · 2 · 5.7 kB | 2.06 · 2 · 5.9 kB | 1.75 · 2 · 6.4 kB | 1.78 · 2 · 5.1 kB | 3.09 · 6 · 6.4 kB |
| Product lookup | 0.30 · 1 · 1.1 kB | 0.22 · 1 · 632 B | 0.48 · 1 · 730 B | 0.27 · 1 · 1.5 kB | n/a | 0.34 · 1 · 769 B |
| Create checkout, 2 lines | 0.29 · 1 · 911 B | 0.29 · 1 · 914 B | 0.54 · 1 · 1.0 kB | 0.31 · 1 · 2.0 kB | 0.29 · 1 · 1.0 kB | 0.47 · 1 · 1.1 kB |
| Set buyer and address | 1.31 · 1 · 6.4 kB | 0.29 · 1 · 1.2 kB | 0.52 · 1 · 1.3 kB | 0.32 · 1 · 2.4 kB | 0.29 · 1 · 1.2 kB | 0.48 · 1 · 1.3 kB |
| **Whole way to ready-to-pay** (2 lines, buyer, address) | 1.61 · 1 · 6.6 kB | 0.56 · 2 · 2.1 kB | 1.03 · 2 · 2.3 kB | 0.68 · 2 · 4.4 kB | 0.54 · 2 · 2.3 kB | 1.03 · 2 · 2.3 kB |
| Complete with payment | n/a | 0.26 · 1 · 1.2 kB | 0.50 · 1 · 1.3 kB | 0.32 · 1 · 2.3 kB | 0.29 · 1 · 1.3 kB | 0.49 · 1 · 1.1 kB |
| Order status | 0.39 · 1 · 1.4 kB | 0.19 · 1 · 803 B | 0.42 · 1 · 892 B | n/a | n/a | 0.46 · 1 · 1.0 kB |
| Store tells the agent (order update) | 0.22 | 0.33 | n/a | n/a | 0.09 | n/a |
| Store tells an agent that has no endpoint | 0.29 | n/a | n/a | n/a | n/a | n/a |

<!-- bench:end -->

**What the numbers say, without spin**

- **On a real network, round trips are the cost.** A cart of two lines with the buyer and the address, ready to pay, is 1 request with DCP where UCP, ACP and MCP take 2: with 80 ms between the agent and the store, 93 ms against 162 ms. The first useful answer takes 343 ms: 20 ms behind UCP and ACP (323 ms), 304 ms ahead of plain MCP (647 ms, 6 requests), and a post-quantum session is open when it arrives.
- **Everything that is one request is the same 81 ms for everyone.** At 80 ms the protocols' own costs disappear into the network; only the number of round trips shows.
- **With no network delay, DCP is not the fastest at anything.** UCP without its optional signatures is. DCP encrypts and authenticates every message; UCP with its RFC 9421 signatures (which authenticate and do not encrypt) is slower than DCP at the median on product lookup and create checkout, level with it on order status, and faster wherever DCP makes a post-quantum signature: the two rows below, and so the whole-journey row at zero delay.
- **Where DCP is slower, and why:**
  - *The first call* costs about 24 kB against the others' 5 to 6 kB, and 3 ms more at zero delay, 20 ms more at 80 ms: one hybrid post-quantum signature (ML-DSA-65 is 3.3 kB) and one signed document with two post-quantum keys. Paid once per agent and store, then the session lasts a day.
  - *«Set buyer and address»* carries a signed receipt of the order (4.4 kB; about 1 ms at zero delay, 6 ms at 80 ms): the store's post-quantum signature over what was asked and what it answered. The others send no such thing on that call.
- **Not comparable, so not compared:** ACP has no product lookup and no order read in its spec (a product feed and order webhooks instead); DCP has no agent-executed payment (the buyer pays on the store's own page). Those cells say «n/a», never a number.

## What each protocol does

| | DCP 1.0 | [UCP](https://ucp.dev/latest/specification/overview/) 2026-08-25 | [ACP](https://github.com/agentic-commerce-protocol/agentic-commerce-protocol) 2026-04-17 | [MCP](https://modelcontextprotocol.io/specification/2026-07-28) 2026-07-28 |
|---|---|---|---|---|
| Made by | Sefid (one company) | Google with Shopify, Etsy, Wayfair, Target, Walmart | OpenAI and Stripe | Agentic AI Foundation (Linux Foundation) |
| Job | the store's journey, both directions | the store's journey: catalog, cart, checkout, orders | checkout, delegated payment, feeds, order updates | calling tools; not commerce-specific |
| Wire | an MCP extension, sealed JSON-RPC | REST, an MCP binding, A2A | REST (OpenAPI) | JSON-RPC over Streamable HTTP |
| Store calls the agent | yes: the same sealed calls, to the agent's endpoint or down its own session ([§3.1](spec/dcp-1.0.md), [§13.5](spec/dcp-1.0.md)) | order webhooks, signed with RFC 9421 ([spec](https://ucp.dev/latest/specification/shopping/order/)) | order webhooks, HMAC-SHA256 (`openapi.agentic_checkout_webhook.yaml`) | inside an open session only |
| Message protection beyond TLS | every message sealed, AES-256-GCM ([§4.5](spec/dcp-1.0.md)) | optional request signatures, no encryption ([spec](https://ucp.dev/latest/specification/signatures/)) | a bearer token; an optional `Signature` header, described as an HMAC ([openapi](https://github.com/agentic-commerce-protocol/agentic-commerce-protocol/blob/main/spec/2026-04-17/openapi/openapi.agentic_checkout.yaml)) | none in the spec |
| Post-quantum | hybrid: X25519 + ML-KEM-768, Ed25519 + ML-DSA-65 ([§4](spec/dcp-1.0.md)) | none named (ES256, ES384, EdDSA) | none named | none named |
| Forward secrecy of its own | yes, in the hello ([§13.1](spec/dcp-1.0.md)) | TLS's | TLS's | TLS's |
| A retried write runs once | idempotency key ([§13.2](spec/dcp-1.0.md)) | `Idempotency-Key`, required | `Idempotency-Key`, required | not defined |
| Several calls in one round trip | pipelines, a step can read an earlier step ([§13.3](spec/dcp-1.0.md)) | no | no | no (batching left the spec in 2025-06-18) |
| Signed proof of the order | hybrid-signed receipt ([§13.4](spec/dcp-1.0.md)) | response signature recommended on `complete_checkout` (classical) | no | no |
| The agent pays for the buyer | **no**: a pay link to the store's own page | yes: payment handlers, AP2 | yes: delegated payment (Shared Payment Token) | no |
| Product search in the protocol | yes ([§9](spec/dcp-1.0.md)) | yes (catalog search and lookup) | no: a product feed | no |
| In production | one agent and one store, since 2026-12-08 (on the base; §13 is days old) | Google and Shopify document live integrations ([Google](https://developers.google.com/merchant/ucp/guides/overview/mcp-transport), [Shopify](https://shopify.dev/docs/agents/checkout/mcp)) | built for ChatGPT; its Instant Checkout ended in March 2026 ([TechCrunch](https://techcrunch.com/2026/03/24/openais-plans-to-make-chatgpt-more-like-amazon-arent-going-so-well)) | everywhere |
| Maturity | 1.0, days old; the hello has had no outside cryptographic review | stable, large adopters | beta | stable |

**Other layers, which DCP does not do and is not measured against:** payment authorization ([AP2](https://fidoalliance.org/google-donates-agent-payments-protocol-to-fido-alliance/), now at the FIDO Alliance, and Mastercard's Verifiable Intent), machine payments ([x402](https://www.linuxfoundation.org/press/linux-foundation-is-launching-the-x402-foundation-and-welcoming-the-contribution-of-the-x402-protocol), [MPP](https://corporate.visa.com/en/sites/visa-perspectives/innovation/visa-card-specification-sdk-for-machine-payments-protocol.html)), agent identity to card networks ([Visa Trusted Agent Protocol](https://corporate.visa.com/en/sites/visa-perspectives/press-releases/visa-unveils-trusted-agent-protocol-for-ai-commerce.html), Mastercard Agent Pay), agent-to-agent messaging (A2A). They sit beside a store protocol, not in its place.

## The idea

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

Five things a careful reader asks of a store protocol, and DCP's one answer to each ([§13](spec/dcp-1.0.md)):

| The question | The answer |
|---|---|
| How many round trips until the first useful answer? | One: the first call rides inside the handshake (`dcp/hello`). |
| If the store's key leaks next year, can this year's traffic be read? | No: the store adds an ephemeral share, and both halves are hybrid post-quantum. |
| A checkout timed out and the agent retried. How many orders? | One: an idempotency key. |
| A purchase is several calls. Why several round trips? | It is not: a pipeline, where a later step reads an earlier one. |
| The agent and the store disagree about the order. Whose log is right? | Neither is needed: the store signed a receipt. |

And a sixth: an agent with no public address (a phone, a desktop) still hears from the store, down its own session (`dcp/listen`).

## Look at a store from a terminal

```bash
cd go && go run ./cmd/dcp inspect https://your-store.example
```

It verifies the store's signed document, shows its keys and what it speaks, lists its public tools with their rules, and times each step. `dcp call <url> <tool> '<json>'` calls one public tool.

## What is here

- **Spec:** [`spec/dcp-1.0.md`](spec/dcp-1.0.md).
- **Go SDK:** [`go/`](go), standard library only. All of DCP 1.0.
  - `oacrypto`: keys, the base handshake, the hello, sealing, canonical JSON.
  - `oa`: discovery, the envelope, cache, the change feed, notices, the server and the client, pipelines, receipts, listen.
- **TypeScript SDK:** [`ts/`](ts) (Bun or Node, `@noble/*`) and **PHP SDK:** [`php/`](php) (PHP 7.4+; hybrid on 8.1+ with `paragonie/pqcrypto_compat`; it runs WordPress and WooCommerce stores).
  - Both speak the base (§0 to §12) and pass the same vectors. They do not speak §13 yet; a Go party talks to them with the base handshake, tested on the real wire.
- **Conformance:** [`conformance/`](conformance): vectors made by the Go SDK and passed by the other two; a TypeScript store and a PHP store each driven by the Go client.
- **Benchmark:** [`bench/`](bench): the store, the six servers, the harness, and the raw results.

## How it was measured

- **The store:** [`bench/store.go`](bench/store.go). 1,000 products from a fixed seed (`catalog.json` is written at each run), carts, checkouts and orders in memory. Every protocol's server calls the same functions.
- **The servers,** each from its spec, with the headers and rules the spec requires enforced:
  - UCP REST and its MCP binding at 2026-08-25 ([`bench/srv_ucp.go`](bench/srv_ucp.go)): `UCP-Agent`, `Request-Id`, `Idempotency-Key` with the 409 rule, `Content-Digest`; «signed» adds RFC 9421 with ES256 on every request, verified by the store.
  - ACP at 2026-04-17 ([`bench/srv_acp.go`](bench/srv_acp.go)): bearer token, `API-Version`, `Idempotency-Key` with the 422 rule.
  - MCP with the official Go SDK 1.9.1 ([`bench/srv_mcp.go`](bench/srv_mcp.go)), its defaults.
  - DCP with this repository's Go SDK ([`bench/srv_dcp.go`](bench/srv_dcp.go)), hybrid keys, `pq: required`, the customer's identity on every private call.
- **The network:** two Linux network namespaces joined by a veth pair, `netem` delay on both ends ([`bench/netns.sh`](bench/netns.sh)); TLS 1.3 with one certificate for every server; Go's `net/http` on both sides of every protocol.
- **Each cell:** warm-up runs first, then the timed runs, one after another on one connection. Wall time is taken around the whole client call; bytes are counted on the TCP connection, both directions, TLS included. «First call» opens a new connection every run.
- **One fix between the two runs, in the harness and not in any protocol:** our HTTP client had a 30 s whole-request timeout. It cut the MCP SDK's long notification stream every 30 s, and after five cuts the SDK closes its session; the first 80 ms run died there after 43 minutes. At zero delay a cell lasts seconds and never met it. The 80 ms run was made after the MCP client was given the same counting transport with no overall timeout ([`bench/main.go`](bench/main.go), `meter.stream`); the SDK's own defaults are untouched.
- **Reproduce:** on a Linux machine with Go 1.27, as root (for the namespaces): `cd bench && go build -o dcp-bench . && bash run.sh 40 500 20 && ./dcp-bench table -dir out`. The raw CSVs of the run above are in [`bench/results/`](bench/results).

**What it does not show**

- The UCP and ACP servers are ours, written from the specs; they are not Google's, Shopify's, OpenAI's or Stripe's code. A real store spends far longer in its database than any protocol spends on the wire.
- The store does no real work (no database, no payment), so the differences shown are the protocols' own costs and nothing else. In production they are a small part of a request.
- One machine (6 cores, Linux, Go 1.27.4), one run per network condition. A pull request with another machine's numbers, or with a vendor's reference server in the harness, is welcome.
- Model time is not here. An agent that thinks for two seconds between calls hides every number in the table except the count of round trips.

## The name

The protocol was published as «Open Action» on 2026-12-08 and became DCP 1.0 two days later. Its first identifiers (`io.github.sefiddev/open-action`, `/.well-known/open-action.json`, the `oa/…` methods) stay exactly as they were: that string is also the domain-separation context of every signature and of the base handshake, so renaming it would have broken every key already deployed. What DCP 1.0 added is named `dcp/…`. A store built on the draft works with every DCP 1.0 agent, unchanged. This repository was `sefiddev/open-action-protocol`; GitHub forwards the old address.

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

License: [Apache-2.0](LICENSE).
