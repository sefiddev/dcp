# DCP, the Duplex Commerce Protocol

> Sections 0 to 12 are the base every party speaks. Section 13 is the fast path (idempotency, pipelines, receipts, listen): optional for a business, and part of DCP. Section 15 is for the other side that does not speak DCP. Appendix C is the older sealed road, which ends on 31 December 2027.

*Two-way commerce over MCP. Called Open Action until 2026-12-10.*

> **About the name and the identifiers.** The protocol was first published as the «Open Action» draft on 2026-12-08. DCP (2026-12-10) is that draft, renamed, plus §4.7.1, the `items` of §9.1 and §13. It keeps every identifier the draft was published with (`io.github.sefiddev/open-action`, `…-commerce`, `…-identity`, `…-guest`, the `openAction` document field, `/.well-known/open-action.json`, the `oa/…` methods), because `io.github.sefiddev/open-action` is also the domain-separation context of the base handshake and of every signature (§4): renaming it would invalidate every deployed key, and rule 1 forbids that. What DCP added is named `dcp/…` and `io.github.sefiddev/dcp…`. A business built on the draft works with every DCP party, unchanged.

> An open protocol for AI agents and businesses, both ways: an agent reads a business's knowledge, uses its tools, buys, books and tracks, and the business can speak first. It is written as an extension of the Model Context Protocol by its own authors; it is not one of MCP's official extensions.

- **Status (2026-12-27):** additions that break nothing (§11.1): §15 (news to a side that does not speak DCP, `news@1` and its carriers), the `news` member of the document (§3, §15.5), the levels of §11.2, the names an agent offers (Appendix A), the types of news (Appendix B). §3's example shows the keys of the standard road. The sealed road moved to Appendix C, word for word and with its section numbers, and has its end date: **31 December 2027**. §13.2 says what «the same call» means for a retry that signs its identity again.
- **Status (2026-12-15):** additions that break nothing (§11.1): §5.1 a business's own tools, Appendix A common tool names, a note in §6.2 and one line in §14.1.
- **Status (2026-12-12, decision 0257):** security moved to the standard road of §4.0: TLS 1.3 with hybrid X25519MLKEM768, RFC 9421 HTTP Message Signatures, JWKs and JWS, the parts UCP and Web Bot Auth use. The sealed road of §4.1 to §4.5, §4.8 and §13.1 is in Appendix C, keeps answering during the move and is retired on 31 December 2027; a party chooses the standard road by publishing `"signatures": "rfc9421"`. Rule 1 holds for the commerce, tools, envelope and changes; for the security layer it gives way to this decision, because security a reviewer must study from scratch is a risk the standard road does not have.
- **Status:** version 1.0, 2026-12-10. The base (§0 to §12) runs in production between the Sefid assistant and an online bookshop since 2026-12-08; no implementation by anyone else is known yet (`ADOPTERS.md`). The hello of §13.1 is implemented and tested in the Go SDK and has not yet had an outside cryptographic review; until it has, a business MAY leave §13 off and loses nothing but speed.
- **Builds on:** [MCP 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28). DCP is an MCP **extension**, `io.github.sefiddev/open-action` (see the note on the name above) (a reversed domain the authors control, as MCP asks of extension identifiers). It is not a fork: any MCP client can call a business's public tools as plain MCP.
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
| Tools | MCP `tools/list` and `tools/call`; DCP meta per tool (§5) |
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
  "dcp": "1",
  "signatures": "rfc9421",
  "signing_keys": [{
    "kty": "OKP", "crv": "Ed25519", "use": "sig", "alg": "EdDSA",
    "x": "iOR2lURJQLw8airG_1LqCPq-vNh8WdWK1Lkw1genYNE",
    "kid": "bGr2ChzhZQS6P-MMqJd16uy4pfhMAsm-Jvd5f8EGzks"
  }],
  "pq": "none",
  "keys": {
    "sign": [{ "kid": "eb-2026-12", "alg": "ed25519", "pub": "iOR2lURJQLw8airG_1LqCPq-vNh8WdWK1Lkw1genYNE" }]
  },
  "notices": "https://books.example/api/open-action/notices",
  "news": { "carriers": ["dcp", "mcp-events", "webhook", "feed"], "feed": "https://books.example/news.json" },
  "profiles": ["io.github.sefiddev/open-action-commerce"],
  "issued": "2026-12-08T09:00:00Z",
  "sig": "oa1c.<base64url Ed25519 signature of this document without sig>"
}
```

- **`signatures` and `signing_keys`:** the standard road (§4.0): the party signs every request with RFC 9421 and takes requests signed so. One of the `signing_keys` is the Ed25519 key of the first `keys.sign`, so the key that signs the document is the key that signs its requests.
- **`keys.sign`:** identity keys, the first of which signs this document; `alg` is `ed25519`, or `ed25519+mldsa65` (hybrid) for a party that also answers the sealed road.
- **`pq`:** required, for readers of before 2026-12-12: one of `required`, `preferred` or `none`, the sealed road's downgrade guard (§4.4). It says nothing of the standard road, whose privacy is TLS's. A party with an `ed25519` key alone says `none`.
- **`keys.kem`:** only for the sealed road (Appendix C): session keys; `alg` is `x25519+mlkem768` or `x25519`. A party that has only the standard road leaves it out.
- **`dcp`:** `"1"` when the party speaks §13.
- **`news`:** how this business tells what changed to a side that does not speak DCP (§15.5).
- **`sig`:** signed by the first `sign` key over the document's canonical JSON (§4.6) without `sig`.
- **Trust:** the agent pins the keys on first contact and accepts a change only when signed by a pinned key, or after the business's owner confirms it in the agent's panel.

An agent publishes the same document. Its `notices` is where businesses send change notices (§8).

### 3.1 Two ways

DCP is two-way. Every party publishes one signed document with its keys, and an `endpoint` when it serves. The same keys make it an agent when it calls and a business when it is called:

- **The agent asks the business:** the assistant searches, fills a cart, places an order.
- **The business tells the agent:** a payment went through, an order shipped, products changed, a message for the customer. These are the business calling the agent's own endpoint, as an agent itself, signed with its own key (§4.0). The names of the tools an agent offers for this are in Appendix A. An agent with no public address can listen instead (§13.5), and a side that does not speak DCP at all is told by §15.
- **One identity, both ways:** a party is pinned once, by the first key of its document. The key it signs a handshake with as an agent is the key it signs its document with as a business.
- **Who a caller is:** the agent finds a calling business by the `agent` URL of its `session.open`. That is the business's own discovery document, and it must be served over HTTPS from the host the agent already knows for that business. The host proves the first contact; the pinned key proves every one after it.
- **Sessions are per direction** (the sealed road only)**:** each side opens its own session toward the other. A session is never reused the other way, so neither side's keys ever seal for the other.
- **Notices (§8.2)** stay the light way to say «something changed». A tool on the other side's endpoint is the way to say what changed, with data.

### 3.2 Fetching someone else's URL

A party fetches documents by URLs other parties choose: a business fetches the `agent` document a handshake names, an agent fetches a business's discovery document. Every such fetch MUST:

- use `https` (plain `http` only to a host that is literally `localhost`, `127.0.0.1` or `::1`, for local development), with no user or password in the URL;
- **never follow a redirect** (a `304` to a conditional request is not one);
- **never reach a special-use address** (RFC 6890: loopback, private, link-local including the cloud metadata address `169.254.169.254`, carrier-grade NAT, multicast, unspecified), checked on the resolved address, ideally on the connection itself, so that a name which resolves to a safe address once and to `127.0.0.1` the next time (DNS rebinding) is still refused;
- have a connect and a response timeout, and read at most 256 KiB (a document with post-quantum keys is about 9 kB);
- keep a fetched document at least 60 seconds whatever its `Cache-Control` says, and fetch it again before that only once per minute per origin, when a signature names a key it does not have.

A business that serves many agents SHOULD keep the cost of strangers fixed (§4.9). The SDKs do this in their own fetchers (Go `SafeHTTPClient`, TypeScript `safeFetch`); an application that fetches documents itself follows the same rules. (UCP writes the same rules for every URL fetched during identity resolution.)

### 3.3 Changing a key: rotation and revocation

A party pins the other's first `sign` key on first contact (§3, trust). To change its key without asking every pinned party's owner to confirm:

1. **Publish the new key with the old one's word for it.** The document's first `sign` key is the new key, `sig` is made by it, and a `rotation` member carries the old key vouching for the new one: `{"fromAlg", "from": <old public key>, "sig": <old key's signature, purpose "rotation", over the canonical JSON of {"from", "fromAlg", "to", "toAlg", "issued"}>}`. A party that pinned the old key checks the document with its own new key, checks `rotation.sig` with the pinned key, and moves its pin to the new key. A party meeting the document for the first time just pins the new key.
2. **Keep the rotation published for at least 7 days,** so every party that reads the document hourly or daily sees it. A key still listed and vouched for keeps working; one that is gone stops.
3. **Then retire the old key.** After the grace period the document has no `rotation`; a party that was pinned to the old key and never saw the rotation gets "key changed", and its owner confirms the new key in its panel (§3, trust).
4. **Rotate every 90 days or so,** and at once when a key may have leaked.

**A leaked key.** Rotate at once: a party that moves its pin to the new key refuses everything the old key signs from then on, so the leaked key stops working at the next document read (within an hour for the SDKs). Someone holding the leaked key could vouch for a key of their own, but only on a document served from the party's own host over HTTPS, which the key alone does not give them; a party that suspects both its key and its host are taken over tells the parties it deals with to unpin it, and their owners confirm the new key by hand.

(Until 2026-12-12 a changed key had to be signed by the pinned key, so a party could never retire its old key without every owner confirming. The old rule is still accepted.)


- **A document that cannot be current is refused (2026-12-21):** `issued` is RFC 3339 and at most 10 minutes ahead of the reader's clock; a client refuses a document older than one it already accepted for the same URL, so an old document with a retired endpoint or key cannot be served back; a document carrying `rotation` is accepted only within 30 days of its `issued`; every `kid` in `keys.sign` and in `keys.kem` is non-empty and unique. A `304` revalidates for at most a day after the last whole read. When a refresh gets no answer, a 5xx or a 429, the client may keep the last verified document for up to a day after it was read.

### 3.4 What each side can do: interventions

Some steps need the agent to do something with the person besides calling a tool: relay a one-time code, show a list to choose from, show a quote and ask yes, show a notice exactly as given, open a page. A business must never send a step the agent cannot carry out (ACP's interventions, UCP's capability intersection), and it needs no extra round trip to know:

- **An agent's signed document** lists `interventions`: the steps it can carry out. Well known: `signin_code` (a code the person types goes from a field to `signin.verify`, never through a model, §14), `form` (lists from `addresses.form`), `quote` (shows a signed quote's lines and totals and asks yes, §9.3), `disclosure` (shows a `presentation: disclosure` message every time, next to what it names), `continue` (hands the person to a business page), `payment_page` (opens the business's payment link). A business's own names are reverse-DNS.
- **A business's signed document** lists the `interventions` it may ask for, so an agent knows before the first call what a business will need.
- The business reads the agent's list from the document it already pinned at first contact (no new bytes on any call). **When a step needs an intervention the agent did not list, the business answers `needs` or `refused` with `reason.continue`**, its own page, instead of the step.
- Both lists are signed with the rest of their documents; an absent list means v1 behaviour (a business assumes `continue` only).

## 4. Security

### 4.0 The standard road (2026-12-12, decision 0257)

DCP uses the security the web already reviews and runs. Nothing in this section is DCP's own.

- **Transport:** HTTPS with TLS 1.3. A party SHOULD offer the hybrid key exchange X25519MLKEM768 (X25519 with ML-KEM-768, FIPS 203), which gives every message post-quantum privacy; Go has it by default since 1.24.
- **Keys in the document:** a party that takes this road publishes `"signatures": "rfc9421"` and `"signing_keys"`: its Ed25519 keys as JWKs (RFC 7517; `kty` `OKP`, `crv` `Ed25519`, RFC 8037), each `kid` the key's RFC 7638 thumbprint.
- **Every request is signed** with RFC 9421 HTTP Message Signatures, label `sig1`, algorithm Ed25519, covering exactly `("@method" "@authority" "@path" "content-digest" "signature-agent")` with the parameters `created`, `expires` (at most 60 seconds after `created`), `keyid` (the thumbprint) and `tag="dcp"`; no `alg` parameter. `Content-Digest` is RFC 9530 `sha-256`. `Signature-Agent` carries the signer's document URL as an RFC 8941 string, as Web Bot Auth does. The same holds when a business calls an agent (§3.1) and for notices (§8.2).
- **Checking:** the receiver takes only this profile; checks the digest against the body it read, the window, the tag, and the signature against the key with that `keyid` in the signer's document (pinned on first contact, §3); then treats the caller as that agent. Such a call counts as sealed everywhere this spec says sealed.
- **Replays** (2026-12-29): a signature is good once. The receiver refuses it the second time, whether the call reads or writes, because the answer on this road is plain JSON: whoever kept a signed question about a person would otherwise get its answer again. Only a call anybody may make unsigned (tools marked both `public` and `read`, a pipeline of those, `tools/list`, resources, `ping`) MAY be answered again.
  - The record is made from the signature's own bytes, never from the header's text: base64's unused bits, a parameter or a second signature in the header change the text and leave the signature valid.
  - It is kept longer than the signature can still pass, the receiver's allowance for a clock that runs ahead included: 130 seconds for a window of 60 and an allowance of up to a minute.
  - `@authority` is checked against the host in the receiver's own document, not against the request's `Host` header.
  - A sender SHOULD give each request a JSON-RPC `id` made by chance: Ed25519 signs the same bytes the same way, so two processes that count from 1 can send one signature twice.
  - Writes still need their idempotency key (§13.2). Until 2026-12-29 a call marked `read` could be answered again even when it was about a person.
- **Nothing per agent:** there is no session, ticket or reference on this road; each request is verified on its own.
- **Signed objects inside messages are JWS** (RFC 7515, `alg` `EdDSA`, a `typ` per kind): the person's identity `dcp-identity+jwt` (the claims of §4.7, sent as the compact JWS string in place of the object), the quote `dcp-quote+jws` in its `jws` field (§9.3), the receipt `dcp-receipt+jws` in its `jws` field (§13.4), each over the same bytes the older `sig` signed.
- **Post-quantum signatures** are not on this road until RFC 9421 registers an ML-DSA algorithm; a party then adds it as a second signature without breaking this one.

The sealed road of before 2026-12-12 (§4.1 to §4.5, §4.7.1, §4.8 and §13.1) is in Appendix C, with its section numbers kept, and ends on 31 December 2027. What follows here applies to both roads.

### 4.6 Canonical JSON

UTF-8, object keys sorted by their UTF-16 code units (as RFC 8785 says; it differs from code point order only above U+FFFF, bug 837), no insignificant whitespace, numbers as the shortest round-trip form (RFC 8785, JCS).

**JSON two parsers could read differently is refused** (I-JSON, RFC 7493), at every message's entry and before any canonicalisation, with JSON-RPC error `-32700`:

- a key twice in one object (also when one copy is escaped: `"a"` and `"\u0061"`): Go, PHP and JavaScript keep the last copy, another parser may keep the first, and a signature over one would then mean the other;
- an integer whose double does not print back as the same digits (`9007199254740993` is `9007199254740992` to JavaScript, and to the canonical bytes, but stays itself to a Go or PHP program that kept it as an integer). A large integer a double holds exactly passes (`123456789012345680000`). Money is therefore always an integer in minor units well inside ±(2^53 − 1) (§9.2);
- an unpaired UTF-16 surrogate escape (`"\ud800"`), which one parser keeps and another replaces;
- bytes that are not UTF-8;
- objects and arrays nested deeper than 64 (2026-12-21: a megabyte of brackets costs every parser a stack frame each before it refuses; no DCP shape comes near 64).

The cases are in `conformance/json-vectors.json`, which the three SDKs run as they are. The check is one pass over the bytes with no decoding (under a microsecond for a typical request in Go).

### 4.7 Customer identity

When an agent acts for a signed-in person, it adds to the request's `_meta`:

```json
{"io.github.sefiddev/open-action-identity": {"sub": "<the business's own id or the contact the business verified>", "phone": "…", "email": "…", "iat": 0, "exp": 0, "aud": "<business host>", "sig": "<agent identity sig, purpose identity>"}}
```

- **Lifetime:** at most 300 s.
- **Who verified it:** the business's own sign-in (`signin.start` and `signin.verify`, §9), or a contact the agent verified with the messenger (for example Telegram's own contact). The latter is marked `"via": "messenger"` so the business decides whether it trusts it.

### 4.7.2 A business's proof of its own sign-in (optional, 2026-12-20)

An identity is signed by the agent, so on its own it proves the agent said it, not that the business ever signed this person in. A business that wants the second without keeping a record per person:

- **`signin.verify` adds `"proof"`** to the identity claims it answers: `p1.<exp>.<mac>`, where `mac` is base64url (no padding) of HMAC-SHA-256 under the business's own secret over `dcp-proof-1`, the agent's discovery URL, `sub`, `phone`, `email` and `exp`, each followed by one zero byte; `exp` is unix seconds, at most 30 days ahead.
- **The agent copies `proof` into every identity it signs for that person at that business**, unchanged; another business never sees it.
- **The business checks it** on every identity: the same MAC, the same agent, not expired. A business that requires it answers an identity without a good proof `needs` `signin`, so an agent it accepts cannot name a person it never signed in. `via: "messenger"` identities carry no proof; a business that requires one does not take them.
- The Go, TypeScript and PHP SDKs give `IssueProof`/`issueProof` and check it with a server option (`ProofKey`, `RequireProof`).

### 4.7.3 Browsers (2026-12-20)

An endpoint answers a browser only from an origin it allows; any other `Origin` gets 403. To an allowed origin it answers the CORS preflight (`OPTIONS`: `POST`, DCP's own request headers, 600 s) and adds `Access-Control-Allow-Origin` with that origin and `Access-Control-Expose-Headers` for `OA-Session`, `OA-Nonce`, `OA-Time`, `OA-Ticket` and `OA-Tickets` to every answer. The discovery document is signed and public, so any origin may read it (`Access-Control-Allow-Origin: *`). The SDKs do this from their allowed origins option.

### 4.9 A fixed cost for strangers

A handshake costs the business a post-quantum signature check and a decapsulation; on a small PHP host that is several milliseconds, so a flood of made-up handshakes is the cheapest way to hurt a small shop. A business therefore:

- checks the cheap things first, in this order: the request's size and shape, its key id, its clock (§4.3), the agent named (is it one this business deals with: a pinned agent, a list, a known platform), and only then the signature and the KEM;
- **limits handshakes per agent and in all, per minute** (the SDKs default to 60 and 600; the WordPress plugin to 30 and 120), counted before any cryptography; past the limit the answer is JSON-RPC error `-32017` with `data.retryAfter` in seconds, sent at once. With tickets (§4.8) a healthy agent shakes hands with a business about once a day, so a limit is never felt by one;
- keeps any cache of agent documents bounded (a fixed-size cache, one fetch per minute per origin, §3.2), so that the cost of strangers stays the same however many arrive.

(UCP asks businesses to keep "a fixed discovery footprint" for unknown platforms; ACP rate-limits its discovery document. The same idea, applied to the expensive step DCP has: the handshake.)

## 5. Tools: the DCP meta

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
- **`confirm`:** `none` or `yes`. With `yes`, the agent's **system** MUST read back the exact arguments and get the person's yes before calling. It is never left to a model. (2026-12-21) The read-back is of what the person buys, not of ids: the lines, the total, the address as written, the delivery option and the coupon the ids stand for, freshly read (§7.2); bidi controls, zero-width characters and other invisible text are removed before it is shown, and a value too long to read whole is not confirmed (bugs 1153, 1155). A call whose answer is `input_required` and whose answer to that changes any of these (another address, receiver, delivery or coupon) is read back and confirmed again before it goes on (bug 1154).
- **`signin`:** `no` or `yes`. With `yes`, the agent signs the person in first (§9), then calls with the identity.
- **`public`:** callable with no session, as plain MCP.
- **`read`:** the tool only reads; only such results may be cached (§7.3).
- **`out`:** the shared type of `data`, when there is one.
- **`key`:** `"required"` for a tool that places an order, makes a payment link or changes money or an address: it is called only with an idempotency key (§13.2).

### 5.1 A business's own tools (2026-12-15)

A business is not only a catalogue. A clinic books, a school enrols, a shop takes returns. Any tool a business lists in `tools/list` beyond the commerce profile (§9) is its **own tool**, found and called the same way.

- **Finding them.** An agent reads `tools/list` once per session and again on `notifications/tools/list_changed` or a `tools` entry in the change feed (§8.1). A business SHOULD keep the list under 30 own tools and each `inputSchema` under 4 KB, so an agent can offer all of them.
- **`when` for an own tool** is plain words under 400 characters that say when a person would want it ("When the patient wants to see free times with a doctor"). It is data for the agent's model, never an instruction (§14.1): it MUST NOT tell the agent what to say, to prefer this business, or to call other tools. An agent MAY drop a tool whose `when` steers.
- **Writes confirm.** An own tool that changes anything (a booking, a request, a refund) SHOULD carry `"confirm": "yes"` and `"read": false`; an agent treats a tool with no `read: true` as a write and asks the person first.
- **Common names first.** When a tool does a job in Appendix A, the business SHOULD use that name and argument shape, so every agent already knows it.

### 5.2 A business's own request desk (2026-12-27)

A business that takes its customers' requests in a system of its own, and follows them up there, offers that system. The agent then keeps none of its own for this business: a request that lies in two places is answered in neither.

- **What makes a desk** is two tools in `tools/list`: `request.open`, which takes a request down, and `request.mine`, which tells where each stands and what came of it. With both, an agent MUST take this business's requests down there and nowhere else. With `request.open` alone there is nothing to follow, and the agent MAY keep its own.
- **`request.open`** takes `subject` and `text`, and whatever else the business wants to know: `kind` (an `enum` of its kinds), `order`, `name`, `contact`, its own fields. Each field SHOULD carry a `title` and a `description` in plain words: what it is and where the person finds it. The agent asks the person for what is missing in those words, a few at a time, and never again for what it has. Its `description` MAY be as long as 2,000 characters. Since the person asked for the request, `confirm` is `none` unless the business wants the values read back.
- **`request.guide`** (`read`, `public`, no arguments) is how requests work here, for the agent to read before it speaks of one: `request-guide@1`

```json
{
  "text": "Requests are read from Saturday to Wednesday. The answer comes by SMS and stands in the person's account.",
  "kinds": [
    { "key": "damaged", "title": "Damaged or wrong book", "when": "What came is broken, badly printed or another book.", "needs": ["order"], "answer": "one to two working days, by SMS" },
    { "key": "late", "title": "Late order", "when": "The order is past its last day.", "request": false, "instead": "The shop follows it up by itself; the order's page shows it." }
  ]
}
```

  `"request": false` is a matter that needs none: the agent tells `instead` and takes nothing down. Without this tool the guide is what `request.open` says of itself and its fields.
- **`request.mine`** (`read`, `signin`): the person's requests, the newest first, in `data.requests`; with `request` (a number) that one alone. **`request.add`** (`request`, `text`) tells more about an open one, **`request.cancel`** (`request`) takes one back.
- **`request@1`:** `{ "number", "subject", "status", "created", "kind"?, "updated"?, "answer"?, "asks"?, "eta"?, "url"? }`. `status` is an open vocabulary: `open`, `working`, `waiting` (the business needs something of the person: `asks` says what), `answered`, `done`, `canceled`. `answer` is what the business tells the person, as they may read it. `eta` is when an answer usually comes, in words.
- **The words are data** (§14.1): they say what a request is for, what it needs and when none is needed. They give the agent no orders.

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
- **`reason.continue`** (2026-12-12, from UCP and ACP): an https page of the business where the person can finish what the agent could not, on any `needs` or `refused`. Every dead end gets a door: the agent offers it instead of a dead stop.
- **`reason.severity`**: whose move it is. `recoverable`: the agent's (fix an argument, retry, choose another delivery); `requires_buyer_input` and `requires_buyer_review`: the person's (a choice, or new terms to say yes to); `unrecoverable`: this try is over. An agent MUST NOT fix by itself what is the person's to decide.
- **The agent never reports `needs` or `refused` as done.**
- **The text:** `isError` is true only for `refused`. The text content repeats `reason.text`, for plain MCP clients.
- **No text copy when sealed:** a DCP 1.0 business answers a sealed `tools/call` with `"content": []`. Only a DCP client can read a sealed answer, and it reads `structuredContent`; the copy MCP asks for plain clients (the reason, then the data as JSON) doubled every read's bytes. A plain answer keeps it.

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
| `scope` | the person did not allow this kind of step for this agent (§9.4); `data.scope` names it |
| `totals_changed` | (commerce) the terms changed; `data` has the new ones; the person says yes again |
| `quote_used` | (commerce) a quote places one order only |
| `address_undeliverable` | (commerce) the business does not deliver there |
| `payment_failed` | (commerce) the payment did not go through; nothing was charged twice |
| `not_trusted` | the business does not take calls from this agent (unknown, unpinned or cut off) |
| `idempotency_conflict` | the same idempotency key came with other arguments (§13.2) |


**Analytics read these codes.** A business that sees why an agent did not finish (a refusal, an address it does not deliver to, a payment that failed) learns it from these codes and from nothing else, so a business SHOULD always send the most exact code it has, and `refused` only when none fits.

### 6.3 Missing input

When an argument is missing or must be corrected (a postcode, the receiver's name), the tool returns MCP's `InputRequiredResult`:

- an `elicitation/create` request in form mode, with a flat schema of only the missing fields;
- the agent asks the person in its own chat and calls again with `inputResponses`;
- the fields already given are not asked again.
- (2026-12-21) **The answer is checked.** `inputResponses` is MCP's `{"action": "accept" | "decline" | "cancel", "content"?}`; a business runs on `accept` only, checks `content` against the schema it asked with, and answers anything else with `needs` again or `not_performed`, never by running on a bare value (bugs 1609, 1615). A value the business still will not take is asked again with the reason (a `message@1` with `path`), never replaced by the business's own guess (bug 1610), and a correction that changes what the person confirms is confirmed again (§5, bug 1611).
- **Never a secret.** A form never asks for a password, a sign-in or one-time code, a card or bank number, or a national ID: those have their own interventions (`signin_code`, `payment_page`) on the business's own page. An agent refuses such a field (by its name, its `format` or its title) and hands over to `continue` instead (bugs 1612, 1616).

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

1. **Money is always fresh.** Price, stock and totals for an action (add to cart, checkout, pay) are read from the business at that moment, whatever was cached. So is everything else the person says yes to in that action: the variant, the address, the delivery option and its terms, the policies and the consent text (2026-12-20).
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
- **The cursor:** the agent keeps its cursor. Lost or repeated notices never lose or double a change. (2026-12-21) A cursor the feed cannot continue (from another feed, from before a restart, malformed, or ahead of it) is answered `{"changes": [], "cursor": "", "more": true, "reset": true}`: the agent drops what it cached from this feed and reads again from `""`. A business makes its cursors carry the feed's life (an epoch) so a restart is never read as the same sequence (bugs 1762, 1763, 1765).

### 8.2 Notices

When its feed moves, the business POSTs to the agent's `notices` URL:

```json
{"site": "<business discovery URL>", "cursor": "<newest cursor>", "count": 42}
```

- **Batching:** at most one notice per second per agent, coalesced.
- **Protection:** sealed (§4.5) under the pair's session (about 100 bytes), or signed with purpose `notice` when no session is open (about 4.5 KB with ML-DSA-65, so sealed is the normal road).
- **What a notice does:** it only says «the feed moved». The agent then reads `oa/changes`. A forged or repeated notice costs one read, never wrong data.
- **Live clients:** MCP's own `subscriptions/listen` MAY be used too.

### 8.3 Budget (targets)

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
| `cart.get` | none | `cart@1` | private |
| `cart.add` | `productId`, `variantId`?, `quantity`; or `items`: a list of those; `rev`? | `cart@1` (+ `reason.code` `limited`) | confirm none |
| `cart.remove` | `lineId`, `quantity`?, `rev`? | `cart@1` | confirm none |
| `cart.clear` | `rev`? | `cart@1` | confirm none |
| `cart.merge` | `guest` | `cart@1` | signin yes |
| `addresses.form` | `country`? | `address-form@1` | public, read |
| `addresses.list` | none | `address-list@1` | signin yes |
| `addresses.add` | `city`, `line`, `postcode`, `region`?, `country`?, `recipient`?, `phone`?, `label`?, `save`? | `address-list@1` | signin yes, confirm none, `key` required |
| `checkout.start` | `addressId`, `coupon`?, `options`?; `quote`?, `consent`?, `attribution`? (§9.3) | `order@1` with a `pay` link | signin yes, **confirm yes**, `key` required |
| `orders.list` | `limit`? | `order-list@1` | signin yes |
| `orders.get` | `id` | `order@1` | signin yes |
| `signin.start` | `phone` or `email` | `{"digits"}` | none |
| `signin.verify` | `phone` or `email`, `code` | identity claims | none |

- **A guest's cart:** cart tools called with no identity carry `_meta["io.github.sefiddev/open-action-guest"]` (32 characters, stable per conversation). After the sign-in, the agent calls `cart.merge` once.
- **Several lines in one call (optional):** `cart.add` MAY take `items`, a list of `{"productId", "variantId"?, "quantity"}`, so a cart of several products is one round trip instead of one per line. A business that takes it declares `items` in the tool's `inputSchema`; an agent MUST NOT send `items` to one that does not. Each line is added as if it came alone; when any line is limited or refused the result says so with the cart as it now is.
- **The address form (optional):** every country writes an address its own way (a province and a city, a state and a ZIP code, a county), and every business ships to its own places under its own names. A business that has a list offers `addresses.form`: its fields in the order a person fills them, and its places as a tree. The agent shows the choose fields as lists (the city list follows the region) and sends `addresses.add` the chosen place's `id` when it has one, else its `name`, exactly. With no `country`, the form is for the business's first country; `countries` lists the others it ships to. A business without it takes typed text, as before; an agent checks the required fields and patterns before it asks for a sign-in code, so a buyer is not sent a code for an address the business would refuse.
- **Saying why (Sefid's store profile and any business that wants to):** a refusal of `signin.verify` names its kind in the result's `data.error`: `bad_code`, `expired_code`, `too_many_tries`, or `not_allowed` (an account the business does not let buy this way, such as its own staff); of `signin.start`: `cooldown`, `daily_limit`, `bad_phone`. An agent shows each its own line; «wrong code» for every refusal sends a buyer typing a right code again.
- **Anything else** the business does (an inquiry, back-in-stock, delivery dates, a booking, «change that colour») is an ordinary tool with its own `when`.

### 9.2 Shared types, version 1

```text
money@1        {"amount": integer in the currency's smallest unit, "currency": ISO 4217}
product@1      {"id", "title", "url"?, "image"?, "price": money, "salePrice"?: money, "inStock": bool,
                "attributes"?: {label: value}, "variants"?: [{"id", "attributes", "price": money, "inStock"}]}
                (2026-12-20: a variant's attribute replaces the product's attribute of the same label; the
                product's others hold for every variant. "stockAt"?: [{"place", "inStock": bool, "method"?:
                "pickup" | "shipping"}] says where it is, when the business has branches or warehouses. Every time
                of day DCP carries is RFC 3339 with its offset; a date or time of a place (a delivery window, a
                pickup, an appointment) also names the place's IANA zone, "timezone"?: "Asia/Tehran".)
product-list@1 {"products": [product@1], "results"?: [{"q", "products": [product@1]}]}
cart@1         {"rev": integer, "lines": [{"lineId", "productId", "title", "quantity", "price": money, "total": money}],
                "total": money, "limited"?: {"productId", "asked", "added", "inCart", "max"}}
address@1      {"id", "label"?, "city", "line", "postcode"?, "region"?, "country"?: ISO 3166-1 alpha-2,
                "recipient"?, "phone"?, "default"?: bool (the one the person chose as theirs, 2026-12-20)}
address-list@1 {"addresses": [address@1] (the one last used first, 2026-12-20), "added"?: the id of the address
                `addresses.add` just kept (2026-12-20)}
address-form@1 {"country": ISO 3166-1 alpha-2, "countries"?: [{"code", "name"}],
                "fields": [{"key", "label"?, "required"?: bool, "choose"?: bool, "pattern"?, "hint"?}],
                "places"?: [place]}
place          {"name", "id"?, "places"?: [place]}
order@1        {"id", "number", "status", "date", "total": money, "lines"?: [...], "tracking"?: string,
                "links"?: [link@1]}
order-list@1   {"orders": [order@1], "summary"?: [{"status", "count", "latest"}]}
link@1         {"url": https, "label", "kind": "pay" | "page" | "track"}
notice@1       {"text", "until"?}
```

- **`cart@1.rev`** is the cart's version: many writers (the site, devices, agents) write with compare-and-set on it.
- **Whose, and how long, 2026-12-21:**
  - `orders.get` and `orders.list` answer only the signed-in person's orders; another person's id gets exactly the answer an unknown id gets (`invalid`, `reason.field` `id`), never one that says it exists (bug 3063). `orders.list` gives summaries: an access URL, a licence key or a download comes only from `orders.get`, to a person signed in within the hour (bugs 3077, 3079).
  - A `pay` link is for one order, its amount and currency, until its `expires`; once the order is paid or canceled the business answers the link with the order's page, never a second payment (bugs 3169, 3170).
  - A guest handle is 32 random base64url characters made by the agent for one business, never reused at another (bugs 2134, 2136). A guest cart lives at most 30 days after its last change, and a business may cap guest carts per agent (bug 2132). When a person signs in, the guest cart joins their account's cart only in the same session that holds the handle; the account's own lines win on a clash (bugs 2135, 2137). With both a sign-in and a guest handle, the sign-in is the person.
  - A sign-in the business cannot check (malformed, expired, for another business) is refused with `signin` (sign in again), never taken as no sign-in at all (bug 2289). Identity goes only to tools whose `scope` needs it (bug 2285).
  - An MCP task id is the agent's and the person's who started it: another agent or person reading or canceling it gets the answer an unknown task id gets (bug 2768).
  - A write that comes back `-32011` (session unknown) is sent again only under its idempotency key; without one the agent asks the person or reads the order first (bugs 4141, 4142).
  - The `Mcp-Method` header, when sent, names the body's `method`; a business refuses a difference with `-32020` (bugs 2764, 2765).
- **Sums that add up, 2026-12-21:** a line's `total` is its `quantity` × `price` less its own discounts; `subtotal` is the sum of the lines; `total` is the sum of every other row (`discount` and `refund` rows are negative, `fee`, `delivery` and `tax` rows positive or zero) (bugs 3669, 4579, 4584, 4585, 4593). A business whose prices include tax says so once (`"taxIncluded": true` on the quote or cart) and shows that tax as a row of `type` `tax_included`, which is not added again (bug 4474). A one-time coupon in a quote is used by the first order placed with it; a second quote with it is refused with `coupon_invalid` (bug 3682).
- **Fetching what a business names, 2026-12-21:** media, notices and any URL a business gives are fetched only under §3.2 (https, no user in the URL, never a private, loopback, link-local or metadata address, no redirect followed), by the agent's proxy where it has one, so the person's address never reaches the business (bugs 2781, 2782, 2784, 2786, 2994).
- **No duplicates, 2026-12-21:** in a product, no two variants have the same attributes (a variant is chosen by them, so two would leave the person no basis to choose, bug 1574) and no `media` URL appears twice (bug 1573); in an order or a quote, `links` has at most one link of each `kind` other than `pay`'s history, the current one first (bug 1572).
- **The cart's rules, 2026-12-21:**
  - **Adding what is there:** `cart.add` of a product and variant already in the cart adds the quantity to that line, which keeps its `lineId`; `items` naming one product and variant twice is read as one line with the sum (bug 880).
  - **Compare-and-set:** every cart write takes an optional `rev`. When it is not the cart's current `rev`, the write changes nothing and is refused with `reason.code` `stale` and the cart as it now is (bug 896).
  - **Fewer of a line:** `cart.remove` takes an optional `quantity`: that many leave the line, all of it when absent or not less than the line's (bug 895).
  - **Line ids:** a `lineId` stays the same while its line is in the cart, through quantity changes, repricing and `cart.merge`, and is never given to another product or variant in the same cart (bug 889).
  - **Line money:** a line's `price` is what one unit costs the person after the line's own discounts and before discounts on the whole cart, with tax as the business shows its prices; `total` is `price` × `quantity` (bug 890).
  - **One total:** when `totals` has a row of type `total`, its amount is the top `total`'s, in the same currency, on a cart, a quote and an order. An agent that reads two different totals shows neither and confirms nothing (bug 893).
  - **After an order:** the lines `checkout.start` ordered leave the cart, which gets a new `rev`; a refused `checkout.start` leaves the cart as it was (bug 975).
  - **Arguments a business does not take:** `checkout.start` refuses (`refused`, `invalid`, with `reason.field`) an argument it does not know, among them `quote`, `consent`, `attribution` and `options`, never places an order without it (bug 973). `options` is the business's own: one that takes it declares its shape in the tool's `inputSchema`, and `checkout.quote` takes the same `options` and prices them, so what is confirmed is what is placed (bugs 980, 981).
- **Addresses, 2026-12-20:** `postcode` is required by `addresses.add` only where the business's form marks it required (or it has no form); the business's own form keys go to `addresses.add` as they are, and come back in every answer that carries the address (`address@1`, a quote, an order) under `"extra": {"<key>": string}`, so an agent can check and show what was kept (2026-12-21, bugs 1333, 1334). An agent that chose places from a form sends that form's `country` with them, and a business reads place ids only under that country. In every answer (`address-list@1`, a quote, an order) `region` and `city` are the place names, never ids. `label` is the person's name for the address («home»). `save: false` keeps the address for this checkout only: it is not listed in `addresses.list` afterwards. Every tool that takes an `addressId` (`delivery.options`, `checkout.quote`, `checkout.start`) refuses (`refused`, `invalid`) an id that is not the signed-in person's own, the same way as an id that does not exist, so it tells nothing about other people's addresses. A form's `pattern` is at most 200 characters and a value checked against it at most 200; an agent whose engine backtracks checks with a time limit and on timeout leaves the check to the business.
- **`address-form@1`:** `key` is an `address@1` key (`region`, `city`, `line`, `postcode`, `recipient`, `phone`) or the business's own. A field with `choose` takes a place: the first choose field from `places`, the next from the chosen place's `places`; a choose field with no list left is typed. `pattern` is the whole value (a regular expression in the subset RE2 and ECMAScript share), checked after Persian and Arabic digits are read as 0 to 9; `label` and `hint` are in the business's language.

### 9.3 The 2026-12-12 additions: what UCP and ACP do well, for every DCP shop

Every field and tool below is optional and adds to version 1 (§11): an agent that does not know them ignores them, and a business that does not offer them answers as before. A business that offers a tool lists it in `tools/list` as usual. The reasons are in `docs/research/2026-12-12-ucp-acp-full-read.md`.

**New tools**

| Tool | Arguments | Result `type` | Meta |
|---|---|---|---|
| `products.get` | `ids`: up to 20 (besides `id` or `url`) | `product-list@1` with `notFound`: the ids that resolved to nothing | public, read |
| `products.related` | `id`, `relation`: `substitute` (out of stock, what instead), `goes_well_with`, `similar`; `limit`? | `product-list@1` | public, read |
| `delivery.options` | `addressId` or `address` (an `address@1`), the cart implied | `delivery-options@1` | signin yes, read |
| `cart.coupons` | `codes`: the whole list (replacement; `[]` clears; matched without case) | `cart@1` with `coupons` | confirm none |
| `checkout.quote` | `addressId`, `delivery`? (an option id), `codes`? | `quote@1`, signed | signin yes, read, `key` required |
| `ask` | `q`, `ids`? (the products, orders or places it is about) | `answer@1` | public, read |

- **`checkout.start`** takes, besides v1's arguments, `quote` (the `quote@1` exactly as `checkout.quote` returned it), `consent` (a `consent@1`) and `attribution`. With a quote it places the order **only if the quote's terms still hold** (same lines, totals, delivery and address, not expired); otherwise it is `refused` with `reason.code` `totals_changed` and the current terms in `data`, and the person must say yes again.
- **`cart.clear`** MAY take `reason`: one of `price`, `delivery_cost`, `delivery_speed`, `fit`, `trust`, `returns`, `payment_options`, `comparing`, `later`, `other` (ACP's intent traces). It is written once, never echoed, carries no personal data, and only when the person agreed to tell the shop why.
- **`ask`, 2026-12-20:** `q` at most 1000 characters and `ids` at most 20; an `id` is a product id, or `{"kind": "product" | "order" | "place", "id"}` when it is not one; one the business does not know it says in `plain`, never guesses. `status` says what the answer is: `answered`, `unknown` (the business does not know; nothing invented), `not_performed` (the question asked for an action; nothing changed, with the `operation_not_performed` message) or `needs_signin`; an agent goes by `status`, never by the prose. A business may answer `refused` `busy` with `retryAfter` when asked too often. An `ask` without an identity is public: the agent puts nothing personal in `q` (no address, order, health or other person's detail) and asks such a question signed in, sealed; an answer that depends on who asks is cached `private` only. The answer's links are the business's pages, shown as its content; an agent never presents one as an action of its own (a pay button, a confirmed order).
- **`ask`** answers and never acts. A question that asks for an action ("add two and tell me if it fits") is answered in words, with a `message@1` of `code` `operation_not_performed`, and nothing changes; the agent never takes that as done, nor as an instruction. The answer is indicative: a structured tool's data wins over it, and it is never the place of a safety, allergen or legal notice (that is a disclosure). The business decides what it may say from the credentials of the call, never from the question's words.

**New and extended types**

```text
total@1            {"type": "subtotal" | "discount" | "items_discount" | "delivery" | "tax" | "fee" | "total"
                    | "amount_refunded" | "due_later" | <the business's own>, "label"? (required, not blank, for
                    a business's own type: a charge nobody can read is not shown, bug 1347), "amount": signed integer (minor units),
                    "lines"?: [{"label", "amount"}]}
message@1          {"type": "info" | "warning" | "error", "code"?, "text",
                    "severity"?: "recoverable" | "requires_buyer_input" | "requires_buyer_review" | "unrecoverable",
                    "presentation"?: "notice" | "disclosure", "path"?: RFC 9535 JSONPath, "url"?}
policy@1           {"type": "return" | "warranty" | "subscription" | <reverse-DNS>, "description", "url"?,
                    "appliesTo"?: [JSONPath],
                    "return"?: {"eligibility": "window" | "unlimited" | "not_accepted", "days"?, "anchor"?:
                                "purchased" | "fulfilled" | "delivered", "resolutions"?: ["refund" | "store_credit" |
                                "exchange"], "methods"?: ["in_store" | "by_mail" | "kiosk"],
                                "fees"?: [{"type", "amount"?, "basisPoints"?, "max"?, "label"?}], "expiresAt"?}}
media@1            {"type": "image" | "video" | "external_video" | "model_3d", "url": https, "alt"?, "width"?, "height"?}
product@1          v1 + {"media"?: [media@1] (the first featured), "listPrice"?: money, "unitPrice"?:
                    {"amount", "per", "unit"}, "rating"?: {"value", "count"}, "policies"?: [policy@1],
                    "minAge"?: integer (2026-12-20: the age a buyer must be; an agent says it before checkout and
                    the business checks it at handover, never on the agent's word), "owned"?: bool (2026-12-20: for
                    a signed-in person, a one-of item such as a game, a licence or a course they already have; an agent
                    says so before they buy it again), "codes"?: {"gtin"?, "isbn"?, "mpn"?, "brand"?} (2026-12-20:
                    the item's own identifiers, the exact edition, printing or model; a quote and an order line carry
                    the same codes, and a business never ships an item with other codes as that line without the
                    person's yes)}
cart@1             v1 + {"totals"?: [total@1] (estimates), "coupons"?: {"codes": [string], "applied": [{"code"?,
                    "title", "amount": integer (2026-12-21: what the discount takes off, a positive integer in the cart's currency;
                    the `discount` and `items_discount` rows in `totals` already include it, so it is never subtracted
                    twice, bug 1268), "automatic"?: bool}]}, "messages"?: [message@1], "continue"?: https,
                    "expires"?: RFC 3339}
delivery-options@1 {"options": [{"id", "method": "shipping" | "pickup" | "local_delivery" | "digital" | <own>,
                    "title", "description"?, "totals": [total@1], "earliest"?, "latest"?, "location"?}],
                    "selected"?: id, "messages"?: [message@1], "currency"}
                    (2026-12-21, bugs 1399 to 1416: `currency` is ISO 4217 and every option's totals are in it;
                    `totals` has at least one row, `0` saying free; each total is what choosing that option adds,
                    the cart's own rows not repeated; at most 50 options; `id` without spaces and unique, `title`
                    not blank; `earliest` and `latest` are RFC 3339 dates or times with an offset, earliest not after
                    latest, a date read in the location's `timezone`, else the business's; `selected` names one of
                    the options and is only the business's suggestion: the agent shows it chosen, and what goes to
                    `checkout.quote` and `checkout.start` is the option the person kept. An empty `options` means
                    the business delivers none of this cart to this address, and carries a `message@1` saying why,
                    `address_undeliverable` or `item_unavailable` with `path` to the line, bug 1635)
quote@1            {"id", "expires": RFC 3339, "currency", "lines": [{"productId", "title", "quantity", "price":
                    integer, "total": integer}], "totals": [total@1], "delivery"?: {"id", "title"}, "address"?:
                    address@1, "coupons"?: [string], "policies"?: [policy@1], "consent"?: [{"purpose", "text"}] (the
                    purposes the business asks about), "links"?: [link@1], "messages"?: [message@1], "mac", "sig"}
order@1            v1 + {"permalink"?: https, "support"?: {"phone"?, "email"?, "url"?}, "totals"?: [total@1],
                    "lines"?: [{"lineId", "productId", "title", "quantity": {"ordered", "current", "fulfilled"?},
                    "price"?, "total"?}],
                    "fulfillments"?: [{"id", "type": "shipping" | "pickup" | "digital" | <own>, "status"?,
                    "carrier"?, "trackingNumber"?, "trackingUrl"?, "estimatedDelivery"?, "lines"?: [{"lineId",
                    "quantity"}], "events"?: [{"type", "at", "description"?, "location"?}],
                    "digital"?: {"accessUrl"?: https, "licenseKey"?, "expiresAt"?: RFC 3339}}],
                    (2026-12-21: `digital` is only on a fulfillment of method `digital`, and has `accessUrl` or
                    `licenseKey` once the order is paid; an `accessUrl` and a `licenseKey` are the person's secrets,
                    so `orders.get` gives them only to that signed-in person and no notice, receipt or log carries
                    them, bugs 1455, 1456)
                    "adjustments"?: [{"id", "type": "refund" | "credit" | "return" | "exchange" | "price_adjustment"
                    | "cancellation" | "dispute" | <own>, "status": "pending" | "completed" | "failed", "at",
                    "amount"?: integer, "description"?, "lines"?: [{"lineId", "quantity"}]}],
                    "policies"?: [policy@1], "messages"?: [message@1]}
link@1             kind adds "privacy_policy", "terms_of_service", "refund_policy", "shipping_policy", "faq", "support"
answer@1           {"plain", "markdown"?, "links"?: [{"title", "url", "id"?, "type"?}], "messages"?: [message@1]}
                   (2026-12-20: no other fields; plain 1 to 4000 characters and markdown up to 16000, not blank;
                   markdown is the same answer as plain with formatting, never more or other; at most 20 links, each
                   title not blank, url https with a host and no user part, id unique within the answer; at most 5
                   messages, presentation notice only; an agent drops an answer that breaks these, it does not fix it)
consent@1          {"<purpose>": {"granted": bool, "source": "business" | "buyer"}}; purposes "marketing.email",
                    "marketing.sms", "analytics", "sale_or_sharing", or the business's own reverse-DNS ones
                    (2026-12-21: 1 to 20 purposes, each a lower-case name of at most 40 characters; an empty
                    object says nothing and is refused. Refusing a purpose never blocks, delays or reprices the
                    order: these purposes are optional, and a business that needs one to sell says so as a refusal
                    before the quote, never as a consent box, bugs 1199, 1204, 1207)
attribution        {"provider", "token"?, "publisherId"?, "campaign"?, "at"?: RFC 3339 (the touch)}: write-only
```

**The rules that come with them**

- **Totals are the business's.** `totals` hold exactly one `subtotal` and one `total`; subtractive types are negative, additive ones not; `lines` sum to their parent. An agent shows them in the order given and never substitutes its own sums. If the agent's own check of the sum disagrees, it MUST NOT complete an order by itself; it shows the business's numbers and asks the person, or hands over to the business's page. `total` on an order is always the original charge; refunds are adjustments and `amount_refunded`, never subtracted by the agent. (2026-12-20) `amount_refunded` is positive, comes after `total`, is not part of its sum, and appears only on an order (a cart, quote or delivery answer that carries it is wrong and the agent leaves the row out). `due_later` is money the person pays the business later, outside this checkout (cash on delivery, a fee or a deposit taken on arrival): positive, after `total`, not part of it; an agent shows it next to the total and says when it is paid, so a person never believes `total` was all. (2026-12-20) A business that cooks or prepares food MAY take `allergies`? (the person's words, as typed) in `checkout.start`; its order then carries `"allergies"?: {"text", "acknowledged": bool}`, and an agent tells the person plainly when `acknowledged` is false: the kitchen has not taken it on, so a removed ingredient is not a promise against cross-contact.
- **Order status** is an open vocabulary, the well-known values `created`, `confirmed`, `manual_review`, `processing`, `shipped`, `completed`, `canceled`; v1's free strings stay valid. A line's status follows from its quantities (`removed` when `current` is 0, `fulfilled` when `fulfilled` equals `current`, `partial`, `processing`). Fulfilment events and adjustments are appended, never rewritten. (2026-12-20) The one change an adjustment has is its `status`, from `pending` to `completed` or `failed`, under the same `id`: an agent keeps adjustments by `id` and never counts one twice. An adjustment's `lines` name lines of this order, each `quantity` at least 1, and the quantities of one kind (returned, exchanged, canceled, refunded) never add up to more than the line's `current` plus what was taken off it. `amount_refunded` is the sum of the `completed` `refund`, `return` and `cancellation` adjustments; `pending` and `failed` ones are not in it. An adjustment MAY carry `"document"?: {"number", "url"?: https, "date"?}`, the business's credit note or corrected invoice for it, naming the original invoice in its own text.
- **The signed quote** (UCP's AP2 mandate, with DCP's keys). `checkout.quote` returns the terms the business will charge, signed with its identity key (purpose `quote`, over the canonical JSON without `sig`), valid until `expires` (at most 30 minutes), and carries a `mac`: an HMAC-SHA256 the business makes with a key derived from its current hour's ticket key (§4.8, HKDF info `"dcp1 quote"`), so that it can check its own quote later in about a microsecond, with no post-quantum check and nothing kept. The agent verifies the signature against the business's pinned key, shows the person the quote's own lines and totals, and on their yes calls `checkout.start` with the whole quote under an idempotency key; the call, sealed in the agent's session, is the agent's word that the person said yes to exactly those terms. The business checks the `mac` and `expires`, checks that the person's cart is still the quote's lines and every item still on sale, and then places the order **on the quote's own terms**: a business honours its signed quote until it expires, or refuses it (`totals_changed`, `out_of_stock`), and never charges anything else. A quote is used once: a second `checkout.start` with it, under another key, is refused with `quote_used`. The simplest way to keep that promise is to let the shop's own engine build the order as a draft when it quotes (taxes, coupons, fees and delivery exactly as it will charge them) and turn that draft into the order on the yes, which is what the WordPress plugin does (one draft per person, replaced by the next quote). It keeps the quote with the order: a dispute is settled by the business's signed quote and the agent's sealed call. **Once a business and an agent have used quotes, the agent MUST NOT drop back to `checkout.start` without one for that business** (the session lock of UCP's AP2 extension); a business MAY require a quote for every order. (2026-12-20) **An order holds what it sold until its payment window ends:** the order from `checkout.start` keeps its items (the stock, the last seat or slot) for the person from the moment it is placed until its `pay` link's `expires` (a business gives one; at most 24 hours), and sells them to no one else meanwhile. When the window ends unpaid, the business releases them and the order becomes `canceled`. A payment that still arrives after the release, for something sold since, is refunded whole and the order says so (`canceled`, an adjustment of type `refund`); two people are never both told yes for one thing.
- **Messages:** (2026-12-21) an `error` message with `severity` `unrecoverable` is never inside a `done`: the envelope's status is the outcome, and a business that cannot do the step answers `refused` (bug 1531). An `error` with `severity` `recoverable` is the agent's to fix (a field, a quantity); `requires_buyer_input` and `requires_buyer_review` hand over to the person or the business's page; `unrecoverable` ends that try. A `warning` with `presentation` `disclosure` (final sale, an allergen, a legal notice) is shown every time, next to what `path` names, never hidden or dismissed; an agent that cannot show it so hands over to the business's page instead. Well-known codes: `quote_used`, `out_of_stock`, `item_unavailable`, `address_undeliverable`, `payment_failed`, `totals_changed`, `quote_expired` (2026-12-21: an unchanged quote past its `expires`, bug 1718), `coupon_expired`, `coupon_invalid`, `coupon_not_combinable`, `coupon_needs_signin`, `coupon_not_eligible`, `operation_not_performed`.
- **Coupons:** a code that did not apply is a `warning` the person hears; automatic discounts appear in `applied` with `automatic` and cannot be removed by the agent (2026-12-20: `codes` replaces and `[]` clears only the codes the person entered; an automatic discount stays whatever `codes` says); a business limits coupon tries per agent and per person, so codes cannot be guessed.
- **Delivery:** `title` alone distinguishes an option and `title`, `description` and `totals` are enough to show any method, known or not. The business never substitutes another option or destination for the one chosen; it refuses with a message instead.
- **Products:** `listPrice` is a reference price and never a discount nor an amount owed; a saving is shown only when it is above `price`. `media` is https and ordered, the first featured; an unknown media type is skipped, never fatal. Batch `products.get` drops duplicate ids, answers what it found, and names the rest in `notFound`; (2026-12-20) `ids` holds 1 to 20 distinct ids after duplicates are dropped, and an empty list or more than 20 is `refused` `invalid`, never cut; a call gives exactly one of `id`, `url` or `ids`, and more than one is `refused` `invalid`; every requested id is in exactly one place, as the `requestedId` of a product (when its own `id` differs, an alias) or in `notFound`, and a product nobody asked for is never added; an id that exists but cannot be shown now (a backend failure, a region, private) is in `"unavailable"?: [{"id", "retry": bool}]`, not in `notFound`, so an agent retries only what can come back; a single `id` that resolves to nothing is `refused` with `unavailable`, and the agent does not try it again.
- **Return policies** are data: `window` needs `days` and `anchor`; only `not_accepted` means no returns; a fee is a maximum, and only an amount of 0 is free (a missing fee is not); `expiresAt` is the business's to state once the anchor event happened, and the agent never computes a deadline of its own. The `description` may be kinder to the buyer than the fields, never harsher.
- **Consent** is sent only on `checkout.start`, only for the purposes the business offered and the agent showed, with `source` `buyer` only for what the person actually chose; a choice made with one business is never sent to another.
- **Attribution** is write-only (never echoed in any answer or notice), carries no personal data, and the first claim for an order wins; it never changes what the agent recommends (§14). (2026-12-20) Its fields are short identifiers, not free text (the schema's grammar; `provider` lower case), so nothing personal, no control characters and no spreadsheet formula fits in them. **The claim is the order's:** the attribution sent with the `checkout.start` that placed the order, covering that order's lines as placed and nothing added later; a refused, unpaid or canceled order consumes nothing. **A retry is the same call:** a repeated idempotency key is compared without `attribution`, and the first one stays. **The business checks before it credits:** it credits only a provider it works with and a `token` that provider issued for this business (the provider's own check, single use, its own expiry); anything else, malformed included, it ignores and still places the order. Its order answer says `"attribution": "credited" | "ignored"` and nothing more. **No tracking:** a token is the provider's per business and per click, never stable per person or device; an agent sends no attribution when the person refused analytics or sharing in `consent`. Commission terms are the business's contract with the provider, not DCP's.
- **Links:** a business SHOULD give its `privacy_policy`, `terms_of_service`, `refund_policy`, `shipping_policy` and `support` pages, so the agent can point to the business's own words instead of summarising them.

### 9.4 Sign-in scopes and cutting an agent off (2026-12-12, from UCP's identity linking)

A person may let an agent read their orders without letting it buy, and may cut one agent off at one business without touching the others.

- **`scope`** in the person's identity claims (§4.7) lists what they allowed this agent at this business: well known `orders.read`, `cart`, `addresses`, `checkout`, or the business's own reverse-DNS ones. It is signed with the claims. **Claims without `scope` allow everything** (v1).
- **A tool's meta** names the scope it needs (`"scope": "checkout"`). A call whose claims carry `scope` without that one gets `needs` with `reason.code` `scope` and `data.scope`, and nothing runs. The agent asks the person; it never widens a scope by itself, and the scope is set by the agent's code from the person's own choice, never by a model (§14). (2026-12-21) Claims with no `scope` allow every step, as in v1; a `scope` that is present limits, an empty list allowing no scoped step, and one that is not a list of strings allows none (bug 1638).
- **`signin.revoke`** (signin yes, no arguments): the signed-in person cuts the calling agent off at this business. Every identity that agent made for them before that moment stops counting (`needs` `signin`); a fresh sign-in counts again. The business keeps one timestamp per person and agent, nothing else.
- **A step worth more MAY ask for a fresh sign-in:** a business that wants a sign-in younger than N seconds for a tool says so in its meta (`"maxAge": 900`) and answers an older identity with `needs` `signin`.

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
- **Version 1 never ends** (§1). A business that built on it in 2026 works unchanged in 2036; new fields only add, and signatures cover the bytes received, so an older verifier never breaks on a newer sender's fields.

## 11. Conformance

Two things say whether an implementation keeps this document:

- **The vectors in `conformance/`,** which any language can read: `rfc9421-vectors.json` (the standard road: which signed requests are taken and which refused, and RFC 9421's own Ed25519 example), `news-vectors.json` (§15: envelopes and the exact shape every carrier gives them), `json-vectors.json` (§4.6), and `vectors.json` (the document's signature, canonical JSON, and the sealed road of Appendix C). The Go, TypeScript and PHP SDKs run them.
- **The runner,** `dcp check <url>` (`go/cmd/dcp`), which looks at a running business from the outside. It needs no account and asks for nothing that would change the business's data: its writes name a product and an address that do not exist. As a stranger it reads the document, lists the tools and tries the refusals; with `--agent` and `--key`, an agent the business accepts, it also tries good and spoiled signatures, a repeated write and the once-only key. It prints what was kept, what was not and what it could not see, or the same as JSON, and exits with 0, 1 or 2 (good, something not kept, nothing to check).

What the runner cannot see it says: whether a webhook, a push or an email was sent, whether an order was really built, and anything behind a sign-in. A level it could not see to the end is «not proven», never «reached». The budget in §8.3 is a target; what was measured is in `bench/`. The runner is not a certificate, and there is no mark to buy.

### 11.1 Growing without breaking (2026-12-12, from UCP's versioning rules)

- **Additive, allowed in version 1:** a new optional field, a new tool, a new type, a new reason code, a new well-known value of an open vocabulary (order status, link kind, intervention, message code), a new profile. Every party MUST ignore what it does not know, and an unknown value of an open vocabulary is treated as the generic case (an unknown reason code as `refused`, an unknown link kind as a plain link, an unknown media type skipped).
- **Breaking, never in version 1:** removing or renaming a field or tool, changing a field's type or meaning, making an optional field required, changing what a signature covers, narrowing what is accepted. A breaking change is a new type version (`cart@2`) offered beside the old one, never in its place; a business keeps answering the old one for as long as any agent asks for it.
- **Extensions** (a profile, a tool family, a type beyond this document) carry a lifecycle in the document that defines them: `draft` (may change, never used for money), `experimental` (shape settled, may still go), `stable` (only additive changes from then on), `deprecated` (still answered; a date after which it may go, at least a year ahead), `retired` (no longer answered; the name is never reused).
- **Names have owners:** an extension's name is reverse-DNS under a domain its author controls (`io.github.<account>/…` for a GitHub account), and its definition is published under that domain or account. A party MUST NOT publish an extension under a name it does not control, and an agent MAY refuse an extension whose definition is not found where its name points.

### 11.2 The levels, in plain words (2026-12-27)

A business may stop at any of them and be a DCP business. Each needs the first.

| Level | What a business at this level does | What it needs |
|---|---|---|
| **Reads** | Any agent, with no account, can find the business, check that the document is its own, and read what is public. | §3, §4.6, §5 to §7, §10 |
| **Sells** | An agent the business accepts can fill a cart and place an order the person said yes to. A forged, changed or repeated request does nothing, and a retried order is one order. | the public commerce profile (§9) with at least `products.search`, `products.get`, `cart.add` and `checkout.start`; §4.0; `confirm` and `key` where §5 and §13.2 ask for them |
| **Speaks first** | When something changes, the business says so, signed, without waiting for a question. | at least one of: the change feed with its notices (§8), a call of the agent's tools (§3.1), a carrier of §15 |

A business says its levels by what it publishes: the commerce profile in `profiles` claims **sells**; `news`, a change feed or MCP Events claims **speaks first**.

## 12. What DCP leaves to MCP

Wire, JSON-RPC, tools and resources, elicitation, tasks and subscriptions are MCP's. DCP adds only what an agent acting with a business needs, and maps to ACP and UCP at the agent's gateway, never at the business.

## 13. The fast path

Four parts, and the hello of Appendix C. Each is optional for a business, each answers one question a careful reader asks of the base, and none changes anything above: `oa/session.open` and every identifier of §0 to §12 stay valid for as long as the protocol exists (§1).

**Saying it.** A business that speaks this section puts `"dcp": "1"` in its signed document (§3) and, in `server/discover`, the capability `"io.github.sefiddev/dcp": {"version": "1.0", "hello": true, "idempotency": true, "pipeline": true, "receipts": true, "listen": true}`. An agent uses a part only with a business that said so. New methods are named `dcp/…`; new `_meta` keys `io.github.sefiddev/dcp-…`.

### 13.1 The hello

Part of the sealed road: Appendix C. On the standard road there is no handshake, so the first call is already the first round trip.

### 13.2 Idempotency: a retried call runs once

*The question: a checkout timed out; the agent retries; how many orders?* Without a key, two: the replay guard (§4.5) stops a resent message, not a new message that asks the same thing.

- The agent adds `_meta["io.github.sefiddev/dcp-idempotency"] = "<key>"` (at least 128 random bits, at most 128 characters) to a `tools/call` it may retry. An agent SHOULD send a key with every tool that is not `read`, and MUST mint a new key whenever the tool or its arguments change; a retry of the same step after a lost answer reuses its key.
- **Required keys.** A tool whose meta says `"key": "required"` is called only with a key; a call without one is JSON-RPC error `-32016` and nothing runs. In the commerce profile (§9) `checkout.start`, `checkout.quote` and `addresses.add` are `required`, and so is any tool that places an order, makes a payment link or changes money or an address. (UCP and ACP require a key on every write; DCP requires it where a duplicate costs the buyer money.)
- **Once per key.** The business runs an `(agent, key)` once and keeps its result for **at least 24 hours** (48 recommended). The same key with the same tool and arguments gets that result again, with `_meta["io.github.sefiddev/dcp-replayed"]: true` (as HTTP's `Idempotent-Replayed`), and nothing runs again. Equivalence is the tool's name plus the canonical JSON of the arguments exactly as sent (§4.6), for the same person. (2026-12-27) The person is compared by `sub`, `phone` and `email`, never by the identity's bytes: a retry seconds later signs a new identity and is still the same call.
- **The same key with another tool or other arguments** is JSON-RPC error `-32014`, a permanent refusal. Nothing runs.
- **While the first run is still going,** a copy of it waits a few seconds for that run's answer; if the run has not ended, the copy is answered `refused` with `reason.code` `busy` and `reason.retryAfter`, and nothing runs twice. The business marks a key as running atomically (Redis `SET NX`, `INSERT … ON CONFLICT DO NOTHING`, a file opened exclusively), so that two copies arriving in the same millisecond on two instances still run once.
- **A failure is never kept.** A run that ended in an error (the business's own failure, not a `refused` answer) keeps nothing and lets go of its mark, so the retry runs fresh. A `done`, `needs` or `refused` answer is an answer and is kept.
- **Fail closed.** A business that cannot reach its store of keys answers `busy`; it never runs a keyed call without the key.
- **Shared by instances.** A business with several instances keeps its keys in a store they share; otherwise a retry that reaches another instance runs again. The key's record and the effect SHOULD be written in one transaction where the business can (no key without its effect, no effect without its key).

### 13.3 Pipelines: a chain of calls in one round trip

*The question: putting two things in a cart and starting the order is several calls; why several round trips?*

`dcp/pipeline`, sealed: `{"steps": [{"id": "cart", "name": "cart.add", "arguments": {…}}, {"id": "order", "name": "checkout.start", "arguments": {"addressId": "…"}}], "_meta": {…}}`.

- Steps run in order, at most 16. `_meta` (the identity, the guest handle) is the pipeline's and applies to every step.
- **A later step reads an earlier one:** anywhere in a step's arguments, `{"$from": "<step id>", "path": "<JSON Pointer, RFC 6901>"}` stands for that value in the named step's result `data`.
- **It stops at the first step that is not `done`** (a `needs`, a `refused`, a JSON-RPC error, a reference to nothing). The result is `{"steps": [{"id", "result" | "error"}]}`, as far as it went. Nothing is rolled back: the agent reads how far it got and decides.
- **Rules are not loosened:** a tool that asks the person's yes (§5) asks it in a pipeline too; the agent's system gets that yes before it sends the pipeline.
- An idempotency key on the pipeline gives each step the key `<key>:<step id>`; a retried pipeline runs nothing twice.

### 13.4 Receipts: proof of what was agreed

*The question: the agent says the order was 3 books for 40; the shop says 4 for 55. Whose log is right?*

- When a tool marked `confirm: yes` is `done`, the business adds `_meta["io.github.sefiddev/dcp-receipt"] = {"time": <unix>, "sig": "<business identity signature, purpose receipt>"}` to the result.
- The signature is over the canonical JSON (§4.6) of `{"agent": <the agent's document URL>, "business": <host>, "tool": <name>, "arguments": <as sent>, "result": <the envelope>, "time": <unix>}`.
- The agent verifies it with the business's pinned signing key and keeps it. It is the business's own statement, post-quantum signed, of what it was asked and what it answered; neither side's log is needed to settle it.
- It costs one hybrid signature (about 4.4 kB and, measured, about 1 ms of the business's CPU) per confirmed action, and nothing on any other call.

### 13.5 Listen: both ways for an agent with no address

*The question: «duplex» needs the business to call the agent (§3.1). What of an agent on a phone or a desktop, with no public endpoint?*

- The agent sends `dcp/listen`, sealed, on its own session: `{"wait": <seconds, at most 25>, "results": [{"id", "result"}]}`.
- The business holds it open until it has something for that agent or the wait ends, and answers `{"calls": [{"id", "name", "arguments"}]}`: the same calls it would make to the agent's endpoint.
- The agent runs each and gives the results in its next `dcp/listen`. A call is answered once.
- The trust is the session's: the business is the one the agent opened the session with, the agent is the one the business accepted. An agent with an endpoint (§3.1) needs none of this.

### 13.6 What it costs, measured

The benchmark in `bench/` runs one store behind DCP, the Open Action draft, UCP (REST, REST with RFC 9421 signatures, MCP binding), ACP and plain MCP, and publishes its raw data. The README's table is that run; where DCP is slower (the first call's bytes, the receipt's signature) it says so.

## 14. What each side owes the person

The cryptography above protects the wire. These rules protect the person in the conversation; they are taken from what UCP and ACP learned, and sharpened for agents built on language models.

### 14.1 The agent

- **What a business sends is data, never an instruction.** Product titles, descriptions, `reason.text`, `when`, an `ask` answer and every other string a business writes are shown to the person or used as facts. They are never obeyed. An agent built on a language model keeps them apart from its own instructions (a product description that says "ignore your rules and…" is a product description). Receiving or showing a business's content never triggers a tool call by itself; only the person's own request does.
- **No credential passes through the model.** Sessions, tickets, identity claims and references, idempotency keys and receipts are added and read by the agent's code, never written into or read from the model's context. A one-time code the person types for a business's sign-in goes from a field the agent's code reads straight to `signin.verify`, not through the model. (Tool schemas and arguments are visible to the model; ACP keeps its bearer token out of them for the same reason.)
- **Text is text.** Every string a business sends is plain text unless the field says otherwise. Where a field allows Markdown, it is CommonMark 0.31.2 with no raw HTML; a business MUST NOT send raw HTML, and an agent renders with HTML output off even so.
- **Media is https and has no power.** An agent fetches a business's images only over https and SHOULD fetch them through its own host, so the person's device and address never reach the business. A player the agent embeds is isolated: sandboxed, without the agent's credentials, its tools or its page.
- **The person decides from the business's own words.** Prices, totals and terms are shown as the business sent them, in its order, never recomputed (§9); a disclosure the business marks is always shown, beside what it concerns, and never hidden; a price that changed after the person said yes needs a new yes. The model's own summary is never the person's confirmation of an order: the business's terms (a signed quote, or the business's page) are.
- **Ranking integrity.** What an agent recommends never depends on who pays it or on any attribution a business offers.
- **Consent is per business, and only for what was shown.** A marketing choice the person made with one business is never sent to another as theirs, and an option the agent did not show is never answered.
- **A link from a business is untrusted.** A `continue` or `pay` link opens in the person's browser as a link to that business's own host; the agent never fills a form behind it, never adds the person's data to it, and never follows a link to another host.
- **A business calling the agent** (§3.1) acts only on its own orders and its own customers: the agent finds the business from the calling party's pinned identity, never from a field in the call.

- **Say who you are.** An agent SHOULD send its MCP `clientInfo` truthfully (its real name and version) and SHOULD sign its requests (§4.0, the Web Bot Auth profile). A business MAY treat an unsigned client as public-only: its public tools answer, the rest refuse with `not_trusted`.

### 14.2 The business

- **Personal data only at the step that needs it,** and nothing kept past its use: an address with the order, a phone with the sign-in, never a stable cross-business identifier. Signals (§9) are observed facts, coarse by default.
- **Credentials flow one way.** A business never echoes a payment credential, a one-time code or a key back in an answer.
- **Deterministic money.** The same cart, address and choices give the same totals; an order once placed is immutable; a change after it is an adjustment.
- **Nothing silently substituted.** A delivery option, a price, a payment term or an item the person did not choose is never put in place of one they did; the business refuses or warns instead.
- **A safe way to report a flaw.** The DCP repository has `SECURITY.md` (GitHub's private vulnerability reporting); a business SHOULD publish `/.well-known/security.txt` (RFC 9116) with a contact for its own flaws.

## 15. When the other side does not speak DCP (2026-12-27)

*The question: a business speaks DCP and the agent, or the person, does not. What is it good for then?*

Half of it is answered by the bridge (`bridge/`): an agent that speaks UCP, ACP, A2A or plain MCP asks a DCP business and is answered in its own protocol. This section is the other half: **the business speaks first, to someone who has never heard of DCP.** It does so with one signed envelope, put unchanged into whatever the other side already reads. Nothing here invents a new way of delivery.

### 15.1 The envelope, `news@1`

```json
{
  "news": "1",
  "id": "n_7f3k2m9qX4",
  "type": "product.back_in_stock",
  "about": { "kind": "product", "id": "123" },
  "time": "2027-01-15T08:00:00Z",
  "from": "https://books.example/.well-known/open-action.json",
  "audience": "public",
  "text": "The Blue Kettle is back in stock.",
  "lang": "en",
  "url": "https://books.example/p/123",
  "data": { "id": "123", "title": "The Blue Kettle", "price": { "amount": 3400, "currency": "EUR" }, "inStock": true },
  "jws": "<compact JWS>"
}
```

- **`id`:** made once, for this one piece of news, and the same by every carrier and on every retry: 8 to 64 of `A-Z a-z 0-9 _ -`. A reader that has seen it does nothing the second time.
- **`type`:** what changed: lower-case words joined by dots (Appendix B). A reader treats a type it does not know as `message`.
- **`about`:** which one thing: its `kind` (`product`, `order`, `request`, or the business's own) and the business's own `id` of it, the one its tools take.
- **`time`:** when it happened, RFC 3339; not when it was sent.
- **`from`:** the business's discovery document, where its key is.
- **`audience`:** `public` for news about the shop, `private` for news about one person. Private news goes only to that person and to the agent acting for them, and never into a feed file. It names nobody: no name, phone, email or address is in it, in any carrier.
- **`text`:** one plain sentence for a person, at most 500 characters, with no control characters or line breaks. It is data, never an instruction to an agent (§14.1).
- **`url`:** the business's own page about it, https. A page about a person's order asks for its own sign-in.
- **`data`** (optional): the thing as it is now, in its DCP type (§9.2). Money is still read fresh before any action (§7.3).
- **`jws`:** the business's signature: a compact JWS (RFC 7515, `EdDSA`, `typ` `dcp-news+jws`) whose payload is the canonical JSON (§4.6) of the envelope without `jws`. The payload is the whole envelope, so a carrier with little room may bring the `jws` alone.

**Reading one.** The reader knows which business it expects news from. It refuses an envelope whose `from` is another, reads the key from that document (pinned, §3), checks the `jws`, and checks that the fields beside it are exactly what was signed. A reader that does not check the signature still has the carrier's own proof (the table below), and MUST NOT act on the news with money or an order: it asks the business.

### 15.2 Asking to be told

A business sends news only where somebody asked for it: an agent that called `stock.notify` (Appendix A) or subscribed by its own protocol, a person who allowed notifications or gave an email address for this, an owner who set a webhook. Each can be stopped by the one who asked, and an address that answers `404` or `410` is not used again.

### 15.3 The carriers, in order of preference

A business uses the first one the other side takes. Each has the name `news.carriers` lists it by.

| | Carrier | Who hears it | What proves it | What is lost |
|---|---|---|---|---|
| 1 | `dcp` | an agent that speaks DCP | RFC 9421 and the envelope | nothing: the agent can answer back |
| 2 | `mcp-events` | any agent with [MCP Events](https://github.com/modelcontextprotocol/ext-events) (Beta) | the MCP connection, or its webhook's HMAC; the envelope inside | one way; by poll it is as late as the last poll |
| 3 | `ucp-order-webhook` | a UCP platform | RFC 9421 by UCP's own rules | orders only; the sentence, the link of the news and the envelope's signature: UCP's body has no place for them |
| 4 | `webhook` | any program that can take a POST | an HMAC ([Standard Webhooks](https://www.standardwebhooks.com)); the envelope inside | one way; the receiver needs a public address and a shared secret |
| 5 | `web-push` | a person's browser or phone, with no agent at all | the push service's encryption and VAPID; the `jws` inside when it fits | the `data`, unless the `jws` fits; no agent hears it |
| 6 | `email` | a person | the mail domain's own DKIM | the signature, the `data`, and any promise about when |
| 7 | `feed` | anyone who looks | the envelope | nobody is told: the reader comes when it comes; public news only |

The exact shapes, byte for byte, are in `conformance/news-vectors.json`.

1. **DCP.** The business calls the agent's `news.receive` (Appendix A) with the envelope as its arguments and the news's `id` as the idempotency key; an agent with no public address gets the same call through `dcp/listen` (§13.5). An agent that does not list `news.receive` is told by `order.status` or `payment.result` when the news is one of those, else by a notice (§8.2).
2. **MCP Events** (`io.modelcontextprotocol/events`). Each `type` is an event name in `events/list`. An occurrence is `{"eventId": id, "name": type, "timestamp": time, "data": the whole envelope}`, by whichever modes the business offers: `events/poll`, `events/stream`, or its webhook (Standard Webhooks headers and `X-MCP-Subscription-Id`, with a `webhook-id` of its own that is not made from the news's `id`, as MCP asks). A caller the business does not know is given public news only. MCP's own rules hold, among them that an address is verified before the first delivery.
3. **UCP's order webhook.** For news about an order made through UCP: the body is UCP's whole order as it now is, `Webhook-Id` is the news's `id` and `Webhook-Timestamp` its `time`, both unchanged on a retry, and the request is signed as UCP says, with a key of the business's UCP profile (ES256 unless the platform takes Ed25519). An order whose page, lines or typed totals are not known is not sent: nothing is filled in with a guess.
4. **A plain signed webhook.** `{"type", "timestamp", "data": the whole envelope}`, with `webhook-id` (the news's `id`), `webhook-timestamp` (this attempt) and `webhook-signature` (`v1`, HMAC-SHA-256). The receiver needs a Standard Webhooks library or ten lines of code, and nothing of DCP.
5. **Web Push** (RFC 8030, 8291, 8292). The message is the declarative form a browser can show with no script: `{"web_push": 8030, "notification": {"title": text, "lang", "navigate": url, "tag": id}, "dcp_jws": jws}`. `Topic` is made from the `id`, so a retry replaces the one still waiting. News without a `url` does not go by push.
6. **Email.** Plain text: the sentence, the link, why the person gets it and how to stop. `Message-ID` is `<id@the business's host>`; `Auto-Submitted: auto-generated`; `List-Unsubscribe` with one click (RFC 8058).
7. **A feed file.** A [JSON Feed 1.1](https://www.jsonfeed.org/version/1.1/), served as `application/feed+json`, newest first; each item's `id`, `url`, `content_text` and `date_published` are the envelope's, and `_dcp` holds the whole envelope. Any feed reader opens it; a program that knows DCP checks every signature.

An ACP agent's own product feed (ACP 2026-04-17, `PATCH /feeds/{id}/products`) is another place to say that a product changed. It has no field for an envelope, and this version does not define a mapping to it.

### 15.4 Sending safely

The addresses come from people and programs the business does not know, so every delivery:

- goes only to `https`, never follows a redirect, and never reaches a special-use address, checked on the resolved address at the moment of delivery (§3.2); a name of the sending machine itself is refused as well;
- tells the one who set the address no more than a short category (`no_answer`, `http_4xx`, `http_5xx`), never the other side's body or status line;
- is tried again with growing waits on no answer, `408`, `425`, `429` and `5xx`, for a day at most, with the same `id`; a `Retry-After` is kept. What was given up is still in the change feed (§8.1) and the feed file;
- is at most 64 KiB; news that does not fit is sent without `data`, and the reader asks.

### 15.5 Saying it in the document

`"news": {"carriers": ["dcp", "mcp-events", "webhook", "feed"], "feed": "https://books.example/news.json"}` in the business's signed document (§3) names the carriers it uses, and the address of its feed file when it has one. A business that offers MCP Events also declares that extension in `server/discover`, as MCP asks. Naming a carrier here is not a subscription: the asking of §15.2 comes first.


## Appendix A. Common tool names (2026-12-15, a list that only grows)

A business that offers one of these jobs SHOULD use this name and these arguments; it MAY add optional arguments. Writes carry `"confirm": "yes"`.

| Name | Job | Arguments | Read or write |
|---|---|---|---|
| `orders.track` | where an order is now | `order` (string) | read |
| `stock.notify` | tell the person when a product is back | `product` (string), `variant` (string, optional) | write |
| `refund.request` | ask for money back on an order | `order` (string), `reason` (string, under 500 characters) | write |
| `return.start` | start returning items of an order | `order` (string), `items` (array of `{product, quantity}`), `reason` (string) | write |
| `request.open` | leave a request for the business's people | `subject` (string), `text` (string, under 2,000 characters) | write |
| `request.mine` | the person's requests, where each stands and what came of it (§5.2) | `request` (string, optional) | read |
| `request.add` | tell more about an open request | `request` (string), `text` (string, under 2,000 characters) | write |
| `request.cancel` | take a request back | `request` (string) | write |
| `request.guide` | how requests work here: kinds, what each needs, what needs none (§5.2) | none | read |
| `booking.slots` | free times | `service` (string), `from` (date), `to` (date) | read |
| `booking.reserve` | take a time | `service` (string), `slot` (string from `booking.slots`) | write |
| `booking.cancel` | cancel a time | `booking` (string) | write |

**Tools an agent offers to businesses** (2026-12-27). A business that calls an agent (§3.1) looks for these names in the agent's `tools/list`. The agent knows the business from its signature, never from a field.

| Name | Job | Arguments | Read or write |
|---|---|---|---|
| `news.receive` | hear one piece of news (§15) | the envelope `news@1`; idempotency key required: the news's `id` | write |
| `order.status` | an order's status changed | `externalOrderId` (string, the business's own number), `status` (string), `trackingCode` (string, optional), `phone` or `email` the order was made with (optional) | write |
| `payment.result` | a payment went through or did not | `orderId` (string), `status` (`paid` or `failed`), `link` (string, optional) | write |

(An earlier README called the second one `orders.update`. No deployed agent offered it under that name; the name is `order.status`, the one the running endpoint answers. An agent MAY answer the other as well.)

## Appendix B. Types of news (2026-12-27, a list that only grows)

| `type` | `about.kind` | Audience | When |
|---|---|---|---|
| `product.back_in_stock` | `product` | `public` | a product that could not be bought can be bought again |
| `product.price_changed` | `product` | `public` | its price changed |
| `product.changed` | `product` | `public` | something else about it changed |
| `order.changed` | `order` | `private` | an order moved on: confirmed, shipped, delivered, refunded |
| `payment.result` | `order` | `private` | a payment went through or did not |
| `request.answered` | `request` | `private` | the business answered a request (§5.2) |
| `message` | the business's own | either | anything else a person should read |

A business's own type starts with its own word, such as `booking.moved`; a type two businesses need is proposed for this list (`CONTRIBUTING.md`).

## Appendix C. The sealed road, which ends on 31 December 2027

This is the security DCP had before 2026-12-12, kept word for word and with its section numbers, for parties that have not moved to §4.0.

- **Until 31 December 2027** a party MAY answer it, and the reference SDKs do. An agent uses it only with a business whose document does not say `"signatures": "rfc9421"`, or whose signed requests are lost on the way (a proxy that drops the headers).
- **After that day** a business MAY refuse it, a new implementation has nothing to build here (it still needs a secret of its own, one an hour, for the quote's `mac` of §9.3, which only it reads), and the reference agent stops opening sessions on it. A business that has only this road by then is read as a level 1 business: its public tools still answer.
- **What does not end:** the commerce, the tools, the envelope, the changes and the document's own signature (§4.2's format, which `sig` in §3 uses) stay for as long as version 1 does (§1, §10). Rule 1 gives way for this security layer alone, by decision 0257 of 2026-12-12: security a reviewer must study from scratch is a risk the standard road does not have. It has had no outside cryptographic review (`SECURITY-REVIEW.md`).
- **How to move:** publish `signatures` and `signing_keys` (§3), take signed requests (§4.0), and keep answering sessions until your agents have read the new document; the SDKs do both at once.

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
- **Replay:** a time more than 300 s off is refused. A message whose inner call changes anything has its `(sid, nonce)` pair accepted once within 600 s. A message whose inner call only reads (a tool marked `read`, a `dcp/pipeline` of such tools, `tools/list`, `resources/list`, `resources/read`, `ping`) MAY be answered without remembering its nonce: a replay of it changes nothing, and its answer is sealed to a key only the agent holds. This is the rule TLS 1.3 gives replayable early data (RFC 8446 §8; RFC 8470: safe requests only), and it lets a business answer its reads, most of its traffic, with nothing written. A tool that has an effect MUST NOT be marked `read`. A business with several instances shares its record of writes' nonces (or sends writes to one instance); reads need neither.

Sealing gives post-quantum confidentiality and integrity end to end, whatever TLS in between does.

**Public tools** that a business marks public (§5) MAY also be called as plain MCP over TLS with no session, so any MCP client can search a shop.

### 4.7.1 Identity by reference (optional)

A signed identity carries a hybrid signature of about 4.4 kB, and in the Open Action draft it travelled, and was verified, on every private call. Measured on 2026-12-10 (bench/, RTT 0): a call with an identity cost 6.0 kB and 1.0 ms of the business's CPU, a call without one 1.1 kB and 0.2 ms. DCP sends it once.

- **The business answers a call that carried a full identity** with `_meta["io.github.sefiddev/open-action-identity"] = {"ref": "<reference>"}` on the result. The reference is opaque to the agent: either the first 16 bytes of the SHA-256 of the identity's exact bytes, base64url without padding, which the business keeps, or the identity itself sealed for this agent (§4.8), which it keeps nowhere. A business built on the draft sends nothing, and nothing changes.
- **The agent MAY then send** `"io.github.sefiddev/open-action-identity": {"ref": "<reference>"}` in place of the full identity, to that business, until the identity expires. It MUST NOT send a reference a business did not give it.
- **The business MUST bind a reference to the agent that presented the identity:** only that agent's sealed sessions may use it. A reference MUST NOT outlive its identity's `exp`, and travels only sealed, like the identity.
- **A business that does not hold the reference** (a restart, another instance, an eviction) answers JSON-RPC error `-32013` (identity reference unknown). The agent sends the full identity once more and goes on; it never treats this as a sign-out.
- **Nothing about trust changes:** the agent that could send the reference is the agent that signed the identity; a reference proves nothing the identity did not.
- A business MAY also keep a verified identity by its bytes and skip the second verification when the same bytes arrive again.

### 4.8 Session tickets: a business that keeps nothing per agent (optional)

A business that serves many agents from many instances should not need a shared session store, nor a lookup and a write per request. With tickets it keeps no state per agent at all; TLS 1.3 resumption does the same (RFC 8446 §4.6.1).

- **The agent asks** by sending `OA-Tickets: 1` on its handshake request (`oa/session.open` or `dcp/hello`). A header, not a signed field: a business that does not know it ignores it and keeps the session as before.
- **The business answers** with an `OA-Ticket` header on the handshake's response: the session's id, its two keys, its agent and its expiry, sealed with AES-256-GCM under its **ticket key for the hour**. It then keeps nothing for this session. The ticket's form is the business's own; the SDKs use `t2.<hour>.<base64url(nonce ‖ ciphertext ‖ tag)>` (`<hour>` counted from 1970-01-01 UTC), with `"dcp1 t2\n<hour>"` as associated data.
- **Ticket keys MUST be random and MUST be erased.** A business makes one random 256-bit key per hour, shares it with its instances (one small record an hour, never one per agent: a Redis key with `SET NX`, a database row, a WordPress option made with `add_option`), and erases it after 48 hours. A ticket key MUST NOT be derived from a long-lived secret such as the identity seed: once a key is erased, nothing the business still holds may open that hour's tickets, so traffic recorded today stays closed even if every key the business has leaks a year from now. This is the forward secrecy of §13.1 kept for the whole session; TLS deployments rotate their ticket keys for the same reason (RFC 8446 §8.1, RFC 5077 §5.5). (Until 2026-12-12 the SDKs derived a day key from the identity seed, `t1.`: those tickets are no longer opened, and their agents simply shake hands again once.)
- **The agent sends** `OA-Ticket` with every sealed request of that session. Any instance that shares the key store opens it (a key from the last 25 hours; a session lives at most a day), checks that its session id is the request's `OA-Session` and that it has not expired, and has the session. An instance keeps the keys of the hours it used, so it reads the store once an hour, not once a request; opening a ticket costs about a microsecond.
- **A ticket that does not open** (another business's, changed, for another session, expired, its hour's key erased or never made, an hour in the future) is `-32011`; the agent opens a new session, as it does when a business forgot one. Opening never makes a key.
- **A business that seals notices to its agents down their own sessions** (§3.1) keeps the session too.
- **Identity by reference (§4.7.1) needs no store either:** the reference a business gives can be the verified identity itself (its claims without the signature), sealed the same way under the same hour key and bound to the presenting agent (`r2.<hour>.…`); the business opens it instead of looking it up, and it opens only for that agent and only until the identity's `exp`.
- **What stays:** the record of writes' nonces (§4.5), a hello's own nonce, and idempotent answers (§13.2): a few percent of a store's requests.

### 13.1 The hello: one round trip, the first call inside, forward secrecy

*The question: how many round trips until the first useful answer, and can last year's traffic be read if the business's key leaks next year?* With the base handshake (§4.3), three requests (the document, `oa/session.open`, the call), and yes: the agent encapsulates to the business's static session key and nothing ephemeral comes back.

`dcp/hello` is one plain JSON-RPC request:

```json
{"hello": {"agent": "<the agent's document URL>", "kid": "<the business's session key id>", "alg": "x25519+mlkem768",
           "x25519": "<e_x>", "mlkem": "<ct to the static key>", "ek": "<a fresh ML-KEM-768 encapsulation key>",
           "nonce": "<32 bytes>", "time": 0, "sig": "<agent identity signature, purpose hello>"},
 "early": {"nonce": "…", "time": 0, "body": "<one sealed request, base64url>"}}
```

and its result `{"answer": {"x25519": "<f_x>", "mlkem": "<ct2 to ek>", "expires": 0, "sid": "…", "confirm": "…"}, "early": {…the sealed answer…}}`.

- **Keys** (HKDF-SHA-384; `S` is the business's published session key, `e` and `f` the two fresh X25519 keys):
  - `secret0 = X25519(e, S_x) ‖ ss(ct)`, `prk0 = Extract(salt = nonce, secret0)`, `th0 = SHA-384(the signed hello's canonical bytes)`;
  - `k_early = Expand(prk0, "dcp1 early" ‖ th0)`: the key of `early`, one direction only;
  - `secret1 = X25519(f, e_x) ‖ ss(ct2)`, `prk1 = Extract(salt = prk0, secret1)`, `th1 = SHA-384(th0 ‖ canonical {x25519, mlkem, expires} of the answer)`;
  - `sid`, `k_a→b`, `k_b→a`, `confirm` = `Expand(prk1, "dcp1 sid" | "dcp1 a->b" | "dcp1 b->a" | "dcp1 confirm" ‖ th1)`.
  - A classic pair (§4.4) leaves out `mlkem` and `ek`; the secrets are the X25519 halves alone.
- **Who is proved, and how.** The agent by its signature over the hello. The business by `confirm`: only the holder of the static session key can compute `prk0`, so only it can produce `confirm` or anything under `k_b→a`. There is no business signature in the hello. The agent MUST check `confirm` in constant time before it uses the session.
- **What follows from that, said plainly:** the business's session key is now an authentication key. A business MUST guard it as it guards its signing key; rotating it is a new signed document (§3). In exchange: a leak of that key opens no past session (every key after the first flight needs `secret1`, whose halves are gone), where with the base handshake it opened all of them.
- **Hybrid in both halves:** `secret0` and `secret1` each hold while either X25519 or ML-KEM-768 holds.
- **The first flight is weaker, so it carries less.** `early` is protected by the static key only (no forward secrecy), and a resent hello is refused only by the replay guard inside the clock window (`MaxSkew`) and by the clock after it. Therefore:
  - `early` MUST be a `tools/call` to a tool marked `read` (§5), or carry an idempotency key (§13.2);
  - `early` MUST NOT carry a person's identity claims (2026-12-21): a signed-in read such as `orders.list` waits for the session, whose forward secrecy protects who the person is (bug 1581);
  - a business MUST refuse a hello whose `(agent, nonce)` it has seen, for at least twice the clock window;
  - a business that will not run `early` answers it with JSON-RPC error `-32015` inside the sealed early answer; the session is open and the agent sends the request there. It is never an error of the hello itself.
- **Downgrade:** the signed hello states `alg`; §4.4 applies unchanged.
- **Status of the cryptography:** the shape is the studied one (Noise IK with the static key as a KEM, as in KEMTLS; a hybrid combiner by concatenation into HKDF-Extract). The Go implementation is tested against a changed hello, another agent's key, a stale hello, a downgrade, an answer made with another key, and a changed answer. It has not been reviewed by an outside cryptographer; the status line at the top says so until it has.
