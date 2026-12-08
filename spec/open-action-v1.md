# Open Action Protocol, version 1 (draft)

*Two-way actions over MCP.*

> **The agent-to-business standard, both ways.** An open, post-quantum way for AI agents to act with any business, and for the business to answer back on its own — read its knowledge, use its tools, buy, book, track, built on the Model Context Protocol.

- **Status:** draft 1, 2026-12-08. First implementations: the Sefid assistant (agent) and an online bookshop (business).
- **Builds on:** [MCP 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28). Open Action is an MCP **extension**, `io.github.sefiddev/open-action` (a reversed domain the authors control, as MCP asks of extension identifiers). It is never a fork: any MCP client can call a business's public tools as plain MCP.
- **License:** Apache-2.0.
- **Key words:** MUST, SHOULD and MAY as in RFC 2119.

## 0. Why

An agent acting for a person with a business needs more than MCP gives today. It needs:

- **Rules enforced by the agent's system:** whether a tool asks the person's yes, and whether it needs the person signed in. These are not hints to a model.
- **Results in shapes every agent draws the same way:** a product, a cart, an order, a payment link.
- **Plain reasons when something is not done,** never read as done.
- **Knowledge and data the business lets the agent cache,** with changes pushed and nothing stale used for money.
- **Business-to-business trust,** post-quantum first, cheap at billions of messages.
- **A contract that never breaks** once a business has built on it.

## 1. The iron rules (forever)

1. **Nothing is removed and no meaning changes.** Everything in a version stays valid as long as the protocol exists.
2. **Every addition is optional.** A receiver MUST ignore fields, tools, types and values it does not know.
3. **Shared types are versioned by name:** `product@1` never changes; a `product@2` may come beside it, and both stay valid.
4. **Algorithms are named in every key and signature,** so a weak one is replaced without changing the protocol.
5. **The reference agent keeps every published version working.** Translating between versions is the agent's burden, never the business's.

## 2. The frozen core

Everything else is described by the business itself. The core is only:

| Part | What |
|---|---|
| Discovery | `/.well-known/open-action.json` (§3) |
| Wire | MCP Streamable HTTP, JSON-RPC 2.0, one POST per message (MCP 2026-07-28) |
| Tools | MCP `tools/list` and `tools/call`; Open Action meta per tool (§5) |
| Knowledge | MCP `resources/list` and `resources/read`; cache meta (§7) |
| Result envelope | `structuredContent` with `oa` (§6) |
| Missing input | MCP `InputRequiredResult` with an elicitation form (§6.3) |
| Security | §4 |
| Changes | `oa/changes` and notices (§8) |

## 3. Discovery

A business publishes `https://<host>/.well-known/open-action.json`:

```json
{
  "openAction": "1",
  "name": "Example Books",
  "endpoint": "https://books.example/api/open-action",
  "mcp": ["2026-07-28"],
  "pq": "preferred",
  "keys": {
    "sign": [{ "kid": "eb-2026-12", "alg": "ed25519+mldsa65", "pub": "<base64url>" }],
    "kem":  [{ "kid": "eb-2026-12", "alg": "x25519+mlkem768", "pub": "<base64url>" }]
  },
  "notices": "https://books.example/api/open-action/notices",
  "profiles": ["io.github.sefiddev/open-action-commerce"],
  "issued": "2026-12-08T09:00:00Z",
  "sig": "<base64url hybrid signature of this document without sig>"
}
```

- **`pq`:** one of `required`, `preferred` or `none`, the downgrade guard of §4.4.
- **`keys.sign`:** identity keys; `alg` is `ed25519+mldsa65` (hybrid) or `ed25519` (classic only).
- **`keys.kem`:** session keys; `alg` is `x25519+mlkem768` or `x25519`.
- **`sig`:** signed by the first `sign` key over the document's canonical JSON (§4.6) without `sig`.
- **Trust:** the agent pins the keys on first contact and accepts a change only when signed by a pinned key, or after the business's owner confirms it in the agent's panel.

An agent publishes the same document. Its `notices` is where businesses send change notices (§8).

### 3.1 Two ways

Open Action is two-way. Every party publishes one signed document with its keys, and an `endpoint` when it serves. The same keys make it an agent when it calls and a business when it is called:

- **The agent asks the business:** the assistant searches, fills a cart, places an order.
- **The business tells the agent:** a payment went through, an order shipped, products changed, a message for the customer. These are the business calling the agent's own endpoint, as an agent itself, over its own sealed session.
- **One identity, both ways:** a party is pinned once, by the first key of its document. The key it signs a handshake with as an agent is the key it signs its document with as a business.
- **Who a caller is:** the agent finds a calling business by the `agent` URL of its `session.open`. That is the business's own discovery document, and it must be served over HTTPS from the host the agent already knows for that business. The host proves the first contact; the pinned key proves every one after it.
- **Sessions are per direction:** each side opens its own session toward the other. A session is never reused the other way, so neither side's keys ever seal for the other.
- **Notices (§8.2)** stay the light way to say «something changed». A tool on the other side's endpoint is the way to say what changed, with data.


## 4. Security: post-quantum first, never stuck

### 4.1 Primitives (Go 1.27 standard library; FIPS 203, FIPS 204, RFC 7748, RFC 8032, RFC 5869)

| Use | Hybrid (preferred) | Classic (fallback) |
|---|---|---|
| Identity signature | Ed25519 **and** ML-DSA-65; both must verify | Ed25519 |
| Session key agreement | X25519 **and** ML-KEM-768, secrets concatenated | X25519 |
| Key derivation | HKDF-SHA-384 | HKDF-SHA-384 |
| Message protection | AES-256-GCM with session keys | same |
| Hash | SHA-384 | SHA-384 |

- **Why both:** if ML-DSA or ML-KEM ever falls, the classic part still holds; if a quantum computer breaks the classic part, the post-quantum part still holds.
- **Symmetric primitives** (AES-256, SHA-384, HMAC) are already safe against known quantum attacks at these sizes.
- **ML-DSA context string:** `io.github.sefiddev/open-action`.

### 4.2 Hybrid signature format

`sig = "oa1." + base64url(ed25519_sig) + "." + base64url(mldsa65_sig)`. Classic: `"oa1c." + base64url(ed25519_sig)`.

The signed message is always `"io.github.sefiddev/open-action\n" + purpose + "\n" + payload` (domain separation). `purpose` is `discovery`, `session`, `identity` or `notice`.

### 4.3 Session (`oa/session`), once per pair, then cheap per message

Signatures are large (ML-DSA-65 is 3,309 bytes) and notices are tiny, so messages are not signed one by one. One handshake makes a session; every message after it is sealed with a 16-byte AES-GCM tag.

1. **The agent (A) sends** `oa/session.open`:
   - `{"agent": <A's discovery URL>, "kid": <B's kem kid>, "x25519": <A's ephemeral pub>, "mlkem": <ML-KEM-768 ciphertext to B's kem key>, "nonce": <32 random bytes>, "alg": "x25519+mlkem768", "time": <unix seconds>}`;
   - plus `"sig"`: A's identity signature over the canonical request without `sig`, purpose `session`.
2. **The business (B) checks:**
   - the time is within 300 s;
   - A's keys are pinned or fetched from A's signed discovery document;
   - the downgrade guard (§4.4) holds;
   - it decapsulates the ML-KEM ciphertext and computes the X25519 shared secret.
3. **Both derive:**
   - `ikm = x25519_secret ‖ mlkem_secret`; classic: `x25519_secret` only;
   - `prk = HKDF-Extract(salt = nonce, ikm)`;
   - `k_ab = HKDF-Expand(prk, "oa1 a->b" ‖ transcript, 32)`;
   - `k_ba = HKDF-Expand(prk, "oa1 b->a" ‖ transcript, 32)`;
   - `sid = base64url(HKDF-Expand(prk, "oa1 sid" ‖ transcript, 16))`;
   - `transcript = SHA-384(canonical request)`.
4. **B answers** `{"sid", "expires", "sig"}`. `sig` is B's identity signature over `sid ‖ transcript`, purpose `session`, which proves B holds its keys. Sessions live at most 24 hours; either side opens a new one at any time.

### 4.4 Downgrade guard

- **The rule:** a classic session is allowed only when one side's discovery document says `"pq": "none"` or lists no hybrid key.
- **Stripping cannot work:** if both list hybrid keys, a classic `session.open` MUST be refused. Discovery documents are signed, so an attacker cannot remove a hybrid key from one.
- **`"pq": "required"`** refuses every classic session.

### 4.5 Sealed messages

Inside a session, an MCP message is sent as:

- **Headers:**
  - `OA-Session: <sid>`
  - `OA-Nonce: <12 random bytes, base64url>`
  - `OA-Time: <unix seconds>`
  - `Content-Type: application/oa-sealed`
- **Body:** `AES-256-GCM(k, nonce, plaintext = the JSON-RPC message, aad = "oa1" ‖ sid ‖ time ‖ method ‖ path)`.
- **Answers** are sealed the same way with the other direction's key.
- **Replay:** a `(sid, nonce)` pair is accepted once within 600 s, and a time more than 300 s off is refused.

Sealing gives post-quantum confidentiality and integrity end to end, whatever TLS in between does.

**Public tools** that a business marks public (§5) MAY also be called as plain MCP over TLS with no session, so any MCP client can search a shop.

### 4.6 Canonical JSON

UTF-8, object keys sorted by code point, no insignificant whitespace, numbers as the shortest round-trip form (RFC 8785, JCS).

### 4.7 Customer identity

When an agent acts for a signed-in person, it adds to the request's `_meta`:

```json
"io.github.sefiddev/open-action-identity": {"sub": "<the business's own id or the contact the business verified>", "phone": "…", "email": "…", "iat": 0, "exp": 0, "aud": "<business host>", "sig": "<agent identity sig, purpose identity>"}
```

- **Lifetime:** at most 300 s.
- **Who verified it:** the business's own sign-in (`signin.start` and `signin.verify`, §9), or a contact the agent verified with the messenger (for example Telegram's own contact). The latter is marked `"via": "messenger"` so the business decides whether it trusts it.

## 5. Tools: the Open Action meta

Every tool in `tools/list` MAY carry `_meta["io.github.sefiddev/open-action"]`:

```json
{
  "when": "When the customer wants to hear when an out-of-stock book is back.",
  "confirm": "none",
  "signin": "yes",
  "public": false,
  "read": false,
  "out": "notice@1",
  "lang": "fa"
}
```

- **`when`:** plain words, for the agent's model and shown to the owner. It is written by the business, or by an owner in plain boxes.
- **`confirm`:** `none` or `yes`. With `yes`, the agent's **system** MUST read back the exact arguments and get the person's yes before calling. It is never left to a model.
- **`signin`:** `no` or `yes`. With `yes`, the agent signs the person in first (§9), then calls with the identity.
- **`public`:** callable with no session, as plain MCP.
- **`read`:** the tool only reads; only such results may be cached (§7.3).
- **`out`:** the shared type of `data`, when there is one.

## 6. The result envelope

### 6.1 Shape

A tool's `structuredContent`:

```json
{
  "oa": "1",
  "status": "done",
  "type": "cart@1",
  "data": { },
  "reason": { "code": "limited", "text": "More than 3 copies need an inquiry; 3 were added.", "lang": "en" },
  "cache": { "mode": "ttl", "ttl": 3600, "version": "v14", "scope": "public" }
}
```

- **`status`:**
  - `done`: what was asked was done or read;
  - `needs`: something comes first (`reason.code` `signin`, `confirm` or `choice`), nothing was done;
  - `refused`: it will not be done as asked; `reason` says why in plain words.
- **The agent never reports `needs` or `refused` as done.**
- **The text:** `isError` is true only for `refused`. The text content repeats `reason.text`, for plain MCP clients.

### 6.2 Standard reason codes (a list that only grows)

| Code | Meaning |
|---|---|
| `signin` | the person must sign in first |
| `confirm` | the person's yes is needed |
| `choice` | several match; `data.options` lists them |
| `limited` | done in part; `data` says how much |
| `unavailable` | out of stock or closed |
| `invalid` | an argument is wrong; `reason.field` names it |
| `busy` | try again after `reason.retryAfter` seconds |
| `conflict` | the data changed meanwhile; read again |
| `refused` | the business's own rule; `reason.text` says it |

### 6.3 Missing input

When an argument is missing or must be corrected (a postcode, the receiver's name), the tool returns MCP's `InputRequiredResult`:

- an `elicitation/create` request in form mode, with a flat schema of only the missing fields;
- the agent asks the person in its own chat and calls again with `inputResponses`;
- the fields already given are not asked again.

## 7. Knowledge and cache

### 7.1 Knowledge

The business's knowledge (pages, policies, frequent questions, product descriptions) is offered as MCP resources:

- `resources/list` gives `uri`, `name`, `mimeType` (`text/markdown` preferred) and `_meta["io.github.sefiddev/open-action"].cache`;
- `resources/read` gives the text.

Agents that cannot read resources still read the site's pages; resources only make it exact and cheaper.

### 7.2 Cache policy (on every result and resource)

| `mode` | Meaning |
|---|---|
| `none` | never keep it; ask every time |
| `ttl` | keep it for `ttl` seconds |
| `until-changed` | keep it until a change notice (§8) names its `version` as old |

- **`scope`:** `public` (the same for everyone) or `private` (this person only; never shared between people).

### 7.3 Safety rules the agent MUST keep

1. **Money is always fresh.** Price, stock and totals for an action (add to cart, checkout, pay) are read from the business at that moment, whatever was cached.
2. **A ceiling:**
   - `until-changed` is still re-checked at least every 24 hours;
   - `ttl` is capped at 7 days;
   - a lost notice never keeps stale data forever.
3. **Cheap re-checks:** `resources/read` and tool reads accept `_meta["io.github.sefiddev/open-action"].ifVersion`; an unchanged item answers `{"oa":"1","status":"done","notModified":true}`.
4. **Private stays private:** a `private` item is keyed by the person and never shown to another.
5. **Business down:** cached knowledge MAY be shown, marked with its time; no action is ever taken on cached data.
6. **The business wins:** on any difference at action time, the business's answer is the truth (`conflict`).

## 8. Changes at scale

### 8.1 The change feed

`oa/changes` takes `{"cursor": "<opaque>", "limit": 1000}` and answers:

```json
{"changes": [{"id": "product:123", "version": "v14", "op": "upsert"}, {"id": "kb:shipping", "version": "v3", "op": "delete"}],
 "cursor": "<opaque>", "more": false}
```

- **The ids:** the types are `product:`, `kb:` and any `<type>:` the business offers.
- **Coalescing:** a change appears once with its latest version, however many times it changed.
- **The cursor:** the agent keeps its cursor. Lost or repeated notices never lose or double a change.

### 8.2 Notices

When its feed moves, the business POSTs to the agent's `notices` URL:

```json
{"site": "<business discovery URL>", "cursor": "<newest cursor>", "count": 42}
```

- **Batching:** at most one notice per second per agent, coalesced.
- **Protection:** sealed (§4.5) under the pair's session (about 100 bytes), or signed with purpose `notice` when no session is open (about 4.5 KB with ML-DSA-65, so sealed is the normal road).
- **What a notice does:** it only says «the feed moved». The agent then reads `oa/changes`. A forged or repeated notice costs one read, never wrong data.
- **Live clients:** MCP's own `subscriptions/listen` MAY be used too.

### 8.3 Budget (targets, measured in conformance §11)

| Measure | Target |
|---|---|
| A notice | ≤ 200 bytes sealed |
| A changes page of 1,000 ids | ≤ 64 KB, zstd if `Accept-Encoding` allows |
| An unchanged re-check | ≤ 150 bytes |
| Per-message overhead in a session | 12-byte nonce + 16-byte tag + headers |
| Handshakes | 1 per pair per day |

## 9. The commerce profile, `io.github.sefiddev/open-action-commerce`

### 9.1 Tools

A business that sells declares this profile and offers any of these tools with these names and shapes:

| Tool | Arguments | Result `type` | Meta |
|---|---|---|---|
| `products.search` | `q`, `queries`?, `limit`?, `sort`? | `product-list@1` | public, read |
| `products.get` | `id` or `url` | `product@1` | public, read |
| `cart.get` | — | `cart@1` | private |
| `cart.add` | `productId`, `variantId`?, `quantity` | `cart@1` (+ `reason.code` `limited`) | confirm none |
| `cart.remove` | `lineId` | `cart@1` | confirm none |
| `cart.clear` | — | `cart@1` | confirm none |
| `cart.merge` | `guest` | `cart@1` | signin yes |
| `addresses.list` | — | `address-list@1` | signin yes |
| `addresses.add` | `city`, `line`, `postcode`, `recipient`?, `phone`? | `address-list@1` | signin yes, confirm none |
| `checkout.start` | `addressId`, `coupon`?, `options`? | `order@1` with a `pay` link | signin yes, **confirm yes** |
| `orders.list` | `limit`? | `order-list@1` | signin yes |
| `orders.get` | `id` | `order@1` | signin yes |
| `signin.start` | `phone` or `email` | `{"digits"}` | — |
| `signin.verify` | `phone` or `email`, `code` | identity claims | — |

- **A guest's cart:** cart tools called with no identity carry `_meta["io.github.sefiddev/open-action-guest"]` (32 characters, stable per conversation). After the sign-in, the agent calls `cart.merge` once.
- **Anything else** the business does (an inquiry, back-in-stock, delivery dates, a booking, «change that colour») is an ordinary tool with its own `when`.

### 9.2 Shared types, version 1

```text
money@1        {"amount": integer in the currency's smallest unit, "currency": ISO 4217}
product@1      {"id", "title", "url"?, "image"?, "price": money, "salePrice"?: money, "inStock": bool,
                "attributes"?: {label: value}, "variants"?: [{"id", "attributes", "price": money, "inStock"}]}
product-list@1 {"products": [product@1], "results"?: [{"q", "products": [product@1]}]}
cart@1         {"rev": integer, "lines": [{"lineId", "productId", "title", "quantity", "price": money, "total": money}],
                "total": money, "limited"?: {"productId", "asked", "added", "inCart", "max"}}
address@1      {"id", "label"?, "city", "line", "postcode"?, "recipient"?, "phone"?}
address-list@1 {"addresses": [address@1]}
order@1        {"id", "number", "status", "date", "total": money, "lines"?: [...], "tracking"?: string,
                "links"?: [link@1]}
order-list@1   {"orders": [order@1], "summary"?: [{"status", "count", "latest"}]}
link@1         {"url": https, "label", "kind": "pay" | "page" | "track"}
notice@1       {"text", "until"?}
```

- **`cart@1.rev`** is the cart's version: many writers (the site, devices, agents) write with compare-and-set on it.

## 10. Versions and MCP rules

- **Every MCP request** (`server/discover`, `tools/*`, `resources/*`) carries in `params._meta`:
  - `io.modelcontextprotocol/protocolVersion`: `"2026-07-28"`;
  - `io.modelcontextprotocol/clientCapabilities`: with `extensions: {"io.github.sefiddev/open-action": {"version": "1"}}`;
  - `io.modelcontextprotocol/clientInfo`.
  A plain request also sends `MCP-Protocol-Version` (equal to `_meta`, else `-32020`), `Mcp-Method`, and `Mcp-Name` for `tools/call` and `resources/read`.
- **The business** declares the extension in `server/discover`: `capabilities.extensions["io.github.sefiddev/open-action"] = {"version": "1", "profiles", "pq", "changes"}`, with `serverInfo` in `_meta["io.modelcontextprotocol/serverInfo"]`. Every result carries `resultType` (`"complete"` or `"input_required"`).
- **Errors as MCP:** a missing `_meta` field is `-32602`, an unknown revision `-32022` with `data.supported` and `data.requested`; both with HTTP 400.
- **Older MCP clients** (2025-11-25, 2025-06-18, 2025-03-26) begin with `initialize` and send no per-request `_meta`. A business SHOULD answer them in their revision: they reach discovery and public tools, which is all plain MCP reaches anyway. Notifications get HTTP 202.
- **Origin:** a present `Origin` that the business does not allow is refused with 403 (MCP's DNS-rebinding rule).
- **The sealed binding (§4.5)** is an HTTP binding of this extension: the body is a sealed JSON-RPC message that carries MCP's `_meta` inside. Its outer request carries no `Mcp-Method` or `Mcp-Name`, so what a person does is not visible to proxies; the inner message carries everything MCP asks.
- **v1 never ends** (§1). A business that built on v1 in 2026 works unchanged in 2036; new fields only add, and signatures cover the bytes received, so an older verifier never breaks on a newer sender's fields.

## 11. Conformance

`conformance/` holds signed test vectors (handshake, sealing, envelope, canonical JSON) and a runner. An implementation is Open Action v1 when it passes them all. The budget in §8.3 is measured by the runner.

## 12. What Open Action leaves to MCP

Wire, JSON-RPC, tools and resources, elicitation, tasks and subscriptions are MCP's. Open Action adds only what an agent acting with a business needs, and maps to ACP and UCP at the agent's gateway, never at the business.
