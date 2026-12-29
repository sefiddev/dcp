# What changed

Dates are when it was written; the specification puts the date beside the words themselves. Version 1 only grows, so nothing here breaks a store or an agent built before it, unless a line says so.

## 2026-12-29

**Fixed, in all three SDKs** (found by reviewing the WordPress plugin as a stranger would)

- A used signature is known by its bytes. It was known by the header's text, so the same signature with base64's unused bits changed, or with a second signature beside it, passed again as a new one.
- It is remembered for 130 seconds. It was remembered for 60, and a signature made by a clock running ahead could pass again after that.
- A signed question about a person is answered once. Any call marked `read` could be asked again with the same signature within its minute, and on this road the answer is plain JSON. Public product reads may still be repeated (§4.0).
- Requests are numbered by chance and not from 1, so two processes of one agent never send the same signature.

**Fixed in PHP**

- `@authority` is checked against the store's own published host, not the request's `Host` header.
- Two copies of one keyed pipeline that arrive together run once; the second waits, then says busy.

## 2026-12-27

**For the other side that does not speak DCP**

- Specification §15: one signed envelope for news (`news@1`), and seven ways to carry it in the shape the other side already reads: DCP, MCP Events, UCP's order webhook, a plain signed webhook, Web Push, email, a feed file.
- Go: package `news` with all seven, delivery that refuses private addresses, and MCP Events by polling (`events/list`, `events/poll`) in the server. Not there: MCP's `events/stream` and `events/subscribe`; the TypeScript and PHP SDKs have no carriers yet.
- The document's `news` member; Appendix B, the types of news.

**For a store that does not speak DCP**

- The bridge reads UCP (REST and MCP, versions 2026-01-23 to 2026-08-25), ACP and plain MCP, and answers in DCP, UCP, ACP, MCP and A2A whichever the store speaks. Tried read-only with real stores: Allbirds, Kith and Deathwish over UCP and MCP.
- Its own UCP and ACP answers were put right in five places against the specifications: a product's description and availability are objects, options are listed, a missing product is an answer with an error status, discounts are below zero, and ACP says which versions it takes.

**For checking**

- `dcp check`, a runner that the specification had promised and that did not exist; `dcp sandbox`; `dcp agent`.
- The levels in plain words: reads, sells, speaks first (§11.2).
- Vectors for RFC 9421 and for news. The Go, TypeScript and PHP SDKs run them.

**Fixed**

- A signed-in call repeated with the same once-only key a second or more later was refused as a conflict (`-32014`) and not given its first answer, because the key was compared with the bytes of an identity that is signed anew each time. It never made a second order. The person is now compared, in all three SDKs (§13.2).
- The TypeScript SDK took a signature with an `alg` parameter, which §4.0 does not allow.

**Named and dated**

- The sealed road is in Appendix C and ends on **31 December 2027**.
- The tools an agent offers to stores are in Appendix A: `news.receive`, `order.status`, `payment.result`. The README used to say `orders.update`, which was never in the specification.
- §3's example shows `signatures` and `signing_keys`.
- New papers: GOVERNANCE, CONTRIBUTING, ROADMAP, ADOPTERS, this file, and an Internet-Draft that is not filed.
- The README was rewritten. It had said that DCP is MCP's official extension (it is an extension by its own authors), that a site connects in minutes (never measured), that nothing is kept per agent (some things are, and are listed now), that no request can be reused (a signed read can, for 60 seconds), and that ACP has no way to tell of product changes (it has a product feed).

## 2026-12-20 and 21

- A store's own proof of its sign-in (§4.7.2), browsers (§4.7.3), stricter documents (§3.3), and many rules for carts, addresses, quotes and orders (§9.2, §9.3).

## 2026-12-15

- A business's own tools (§5.1) and the common names (Appendix A).

## 2026-12-12

- Security moved to published standards: RFC 9421, JWK, JWS, TLS 1.3 (§4.0).
- From UCP and ACP: typed totals, delivery options, signed quotes, coupons, policies, scopes (§9.3, §9.4).

## 2026-12-10

- Version 1.0 under the name DCP: once-only keys, pipelines, receipts, listen (§13).

## 2026-12-08

- First published, as the «Open Action» draft. In production between Sefid and an online bookshop the same day.
