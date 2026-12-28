<div align="center">

# DCP

### Duplex Commerce Protocol

An open protocol for online stores and AI agents, in which the store can speak first.

[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Specification 1.0](https://img.shields.io/badge/specification-1.0-6f42c1)](spec/dcp-1.0.md)
[![Signatures](https://img.shields.io/badge/RFC%209421-Ed25519-0b7285)](#security)
[![SDKs](https://img.shields.io/badge/SDKs-Go%20%C2%B7%20TypeScript%20%C2%B7%20PHP-2ea44f)](#build-with-it)

[Specification](spec/dcp-1.0.md) · [Check a store](#check-a-store) · [Roadmap](ROADMAP.md) · [Who uses it](ADOPTERS.md) · [Who decides](GOVERNANCE.md)

</div>

---

**What it is.** An AI agent can already search a shop and place an order. A week later the shop has something to say: the parcel left, the book is back in stock, the payment did not go through. DCP is the open protocol for both halves of that conversation: the agent asks the store, and the store tells the agent or the person, in one signed form.

**It is useful when only the store speaks it.** A store that speaks DCP can:

- **be asked** by agents that speak UCP, ACP, A2A or plain MCP, through the [bridge](bridge);
- **tell its news** to a side that has never heard of DCP: an MCP Events client, a UCP platform, any program that takes a webhook, a browser, a mailbox or a feed reader ([how](spec/dcp-1.0.md#15-when-the-other-side-does-not-speak-dcp-2026-12-27)).

So nobody has to wait for anybody else to adopt it.

**Where it stands** (27 December 2026). In production since 8 December 2026, between the assistant [Sefid](https://sefid.dev) and an online bookshop; the same team built both sides. The specification, three SDKs, the test vectors and the checker are here under Apache-2.0. The next step is an implementation that is not ours, and whoever writes it gets [a vote equal to ours](GOVERNANCE.md). What has not been reviewed from outside yet is said under [Security](#security).

**See it work,** on your own machine, in one command (Go 1.27.5 or later):

```bash
git clone https://github.com/sefiddev/dcp && cd dcp/go && go run ./cmd/dcp sandbox
```

It starts a small shop, a small agent and a receiver that knows nothing of DCP. The agent buys a kettle; then the shop gets a delivery and says «back in stock» to both.

## Next to the others

Most of what a store protocol needs, UCP, ACP and MCP do too: search, carts, typed totals, orders, signed requests. This table is about where they differ.

| | **DCP 1.0** | UCP 2026-08-25 | ACP 2026-04-17 | MCP 2026-07-28 with [Events](https://github.com/modelcontextprotocol/ext-events) (Beta) |
|---|---|---|---|---|
| Search, cart and order in shapes every agent knows | yes | yes | yes | no: each server has its own tools |
| The agent can pay inside the chat | **no:** the buyer pays on the store's page | yes | yes | no payments |
| The store tells that an order changed | yes, typed and signed | yes, a signed webhook with the whole order | yes, a signed webhook with the whole order | yes, in the server's own shape |
| The store tells of anything else (back in stock, a new price, an answer) | yes, typed and signed | not in this release; a catalog feed is on its main branch | products only: the store writes to a feed the agent hosts | yes, in the server's own shape |
| News to an agent with no public address | yes, by listening or polling; its key document must be hosted somewhere | no, a webhook address is needed | no, a webhook address is needed | yes, by polling or an open stream |
| The store can call the agent's tools and get an answer | yes | no | no | no |
| Who stands behind it | one company | a council with people from Google, Shopify, Amazon, Microsoft, Meta, Stripe and others | OpenAI and Stripe | a Linux Foundation project |

<sub>Read from each protocol's own published text on 27 December 2026. «No» means the text does not have it, not that nobody could build it. If a cell is wrong or out of date, please open an issue.</sub>

**When to choose another.** If you want agents to pay inside the chat, or to be listed in the large assistants today, start with UCP or ACP. DCP does not compete with MCP: it is written on top of it, as an extension by its own authors (not one of MCP's official extensions), and any MCP client can use a DCP store's public tools.

## Check a store

No account, no sign-up, nothing to install but Go. It works on your own machine and on the internet.

```bash
cd go
go run ./cmd/dcp check https://your-store.example
```

The report goes level by level, in plain words: **reads** (any agent can find the store and read what is public), **sells** (a signed order runs once, and a forged or changed one does nothing), **speaks first** (the store tells what changed). It says what passed, what failed with the section of the specification, and what it could not see.

- `--json` for a program, `--level sells` to ask for a level. Exit code 0 is good, 1 is something not kept, 2 is nothing to check.
- To try the signed part, make a test agent with `dcp agent https://you.example/agent.json`, let that address in at your own store, and add `--agent` and `--key`. It names a product and an address that do not exist, so no order is placed.

## How it works

Each side publishes one signed document with its address and its public key. Every request is signed with RFC 9421 HTTP Message Signatures and travels over TLS 1.3. There is no handshake: the first call is the first round trip.

```mermaid
sequenceDiagram
    autonumber
    participant A as Agent
    participant S as Store
    participant P as Anyone else
    A->>S: GET /.well-known/open-action.json
    S-->>A: address, tools, its key
    A->>S: products.search, cart.add, checkout.quote (signed)
    S-->>A: results, and the store's signed terms
    A->>S: checkout.start with those terms and a once-only key
    S-->>A: the order, a signed receipt, the store's payment page
    Note over S,P: days later, nobody asked
    S->>A: order.status, payment.result, news.receive (signed by the store)
    S->>P: the same news by MCP Events, webhook, push, email or feed
```

| Question | Answer |
|---|---|
| The book you asked about is back next week. How do you find out? | The store signs one piece of news with an id used once, and sends it by the first way you or your agent can take. |
| The agent is an app on a phone, with no public address. Can the store reach it? | Yes, while the app is open or wakes: it asks `dcp/listen` and runs the calls that come back. Its key document still has to be hosted on a web address, for example by the app's maker. |
| The answer to an order got lost. Does the retry buy twice? | No. An order is taken only with a once-only key; the same key gives the first answer again. |
| A size ran out between «add to cart» and «pay». What does the agent say? | The answer is `needs` or `refused` in the store's own words, with a page of the store to continue on. |
| Who takes the money? | The store, on its own payment page. The agent never sees a card. |

## What a store offers

The commerce profile ([§9](spec/dcp-1.0.md#9-the-commerce-profile-iogithubsefiddevopen-action-commerce)) names the tools and their shapes. A store offers those it has. Each says whether it is public, needs a sign-in, needs the person's yes, or needs a once-only key.

| | Tools |
|---|---|
| **Catalog** | `products.search` · `products.get` · `products.related` |
| **Cart** | `cart.get` · `cart.add` · `cart.remove` · `cart.clear` · `cart.merge` · `cart.coupons` |
| **Addresses** | `addresses.form` (the store's own countries and regions) · `addresses.list` · `addresses.add` |
| **Checkout** | `delivery.options` · `checkout.quote` (signed terms) · `checkout.start` (the order and the payment page) |
| **Orders** | `orders.list` · `orders.get` |
| **The person** | `signin.start` · `signin.verify` (the store's own code) · `signin.revoke` |
| **Its own** | bookings, returns, requests, anything ([§5.1](spec/dcp-1.0.md#51-a-businesss-own-tools-2026-12-15)), under [common names](spec/dcp-1.0.md#appendix-a-common-tool-names-2026-12-15-a-list-that-only-grows) where there is one |

Money is a whole number in the currency's smallest unit. An agent shows the store's totals and does no sums of its own.

## Build with it

| | Where | What it does |
|---|---|---|
| Go | [`go/`](go) | store and agent; `news` (the envelope and all seven carriers); `dcp`, the terminal tool |
| TypeScript (Bun or Node) | [`ts/`](ts) | store and agent; no carriers yet |
| PHP 7.4 or later | [`php/`](php) | store and agent; no `dcp/listen` (a PHP request cannot be held open) and no carriers yet |
| WooCommerce | [sefid-wp-kit](https://github.com/sefiddev/sefid-wp-kit) | a plugin that gives a shop its document and the catalog, cart, address, checkout and quote tools from WooCommerce's own data. It has no `orders.list` or `orders.get` under those names, and no sign-in code of its own. By default it takes orders from Sefid's agent only; its readme says how to let another in |
| Bridge | [`bridge/`](bridge) | answers UCP (REST, MCP, A2A), ACP and plain MCP in front of a DCP store |

Telling news from Go:

```go
e, err := news.Sign(news.Envelope{Type: news.ProductBack, About: news.About{Kind: "product", ID: "123"},
	From: "https://books.example/.well-known/open-action.json", Audience: news.Public,
	Text: "The Blue Kettle is back in stock.", URL: "https://books.example/p/123"}, shopKey, time.Now())
m, err := news.Webhook(e, theirAddress, theirSecret, time.Now()) // or MCPWebhook, UCPOrderWebhook, WebPush, Email, FeedFile
outcome := sender.Send(ctx, m)                                   // https only, no redirect, never a private address
```

**In another language:** the [vectors](conformance) hold requests to take and to refuse, and the exact shape of every carrier.

## Security

DCP uses standards that others use too, and puts them together. The parts are well reviewed; **our use of them has not had an outside review.** What we tested ourselves, and the questions we would like answered, are in [`SECURITY-REVIEW.md`](SECURITY-REVIEW.md).

| What | Standard |
|---|---|
| Privacy on the way | TLS 1.3; the hybrid post-quantum key exchange X25519MLKEM768 where both ends offer it (Go does by default) |
| Who is calling | RFC 9421 HTTP Message Signatures, Ed25519, over the method, host, path, body digest and the caller's document address; good for 60 seconds |
| The body was not changed | `Content-Digest`, RFC 9530 |
| Where the keys are | the party's own document, as JWKs (RFC 7517, 8037) named by RFC 7638 thumbprints |
| The person's identity, the quote, the receipt, a piece of news | JWS (RFC 7515), EdDSA, a `typ` for each |

- **Repeats.** A write is refused the second time its signature is seen. A signed read may be answered again within its 60 seconds, so someone who can read the traffic (a proxy that ends TLS) can repeat a read in that time; it cannot change one, or make a new one.
- **What a store keeps.** No session per agent on this road. It does keep: the key of each agent it accepts, the signatures of writes for 60 seconds, the answers of keyed calls for at least 24 hours, and who asked to be told what.
- **What an accepted agent is trusted with.** It says which person it acts for, and signs that. A store that wants its own proof of a sign-in can ask for one ([§4.7.2](spec/dcp-1.0.md#472-a-businesss-proof-of-its-own-sign-in-optional-2026-12-20)).
- **What this does not protect against.** A store's or an agent's server that was broken into, since it holds its own key; and someone in the middle at the very first contact, when the key is learned over TLS alone.
- **Addresses given by strangers** are fetched and written to only over https, with no redirect, and never at a private address, checked on the connection itself.
- **Written by us, not a library:** RFC 9421's signature base in the PHP SDK, the Web Push encryption in `go/news` (it gives RFC 8291's own example byte for byte), and the older sealed road of [Appendix C](spec/dcp-1.0.md#appendix-c-the-sealed-road-which-ends-on-31-december-2027), which ends on 31 December 2027.

Found a hole? [`SECURITY.md`](SECURITY.md).

### Run the tests yourself

```bash
cd go && go vet ./... && go test ./...                      # add -race if you have the memory
cd ts && bun install && bun test && bunx tsc --noEmit
cd php && composer install && php tests/sig.php && php tests/vectors.php && php tests/vectors9421.php && php tests/client.php
cd go && go test -tags interop ./oa                         # Go against the TypeScript and PHP stores, after the two installs
cd bridge && go test ./...
```

## In this repository

[`spec/`](spec) the specification and JSON Schemas · [`conformance/`](conformance) the vectors · [`go/`](go) [`ts/`](ts) [`php/`](php) the SDKs · [`bridge/`](bridge) · [`bench/`](bench) our own benchmark with its raw results · [`draft/`](draft) an Internet-Draft, not filed · [`ROADMAP.md`](ROADMAP.md) · [`GOVERNANCE.md`](GOVERNANCE.md) · [`CONTRIBUTING.md`](CONTRIBUTING.md) · [`CHANGELOG.md`](CHANGELOG.md) · [`ADOPTERS.md`](ADOPTERS.md)

## The name

This was published as «Open Action» on 8 December 2026 and renamed DCP two days later. The first identifiers stayed (`io.github.sefiddev/open-action`, `/.well-known/open-action.json`, the `oa/…` methods), because keys already in use are bound to them. What came after is named `dcp/…`.

## License

[Apache-2.0](LICENSE).
