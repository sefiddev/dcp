# Where DCP goes, 2027 to 2030

Every line can be tested by someone who does not trust us: it says what to run or where to look. A line that needs other people says so; it is an aim, not a promise about them. What was missed stays on the page, with the date it was missed.

## 2027

| By | What | How to test it |
|---|---|---|
| 31 March | The TypeScript and PHP SDKs carry news (§15): at least the plain webhook, MCP Events and the feed file | their tests run every case of `conformance/news-vectors.json` that names those carriers |
| 31 March | The Internet-Draft in `draft/` is filed with the IETF, for its work on agent protocols | it has an address on datatracker.ietf.org |
| 31 March | The WooCommerce plugin tells «back in stock» by webhook and feed file | `dcp check` on a WooCommerce shop shows «speaks first: reached» |
| 30 June | The first outside security review, published whole | the report is linked from `SECURITY-REVIEW.md` with what was fixed |
| 30 June | The Go server answers MCP Events by stream and by webhook too, if the extension is still what it is in Beta | MCP's own Events client reads news from `dcp sandbox --keep` |
| 30 September | `dcp check` as one file to download, for macOS, Linux and Windows | it runs on a machine without Go |
| 31 December | **The sealed road ends** (Appendix C) | the SDKs' clients open no session after that date; a store with only the old road gets «reads» at most |
| 31 December | *Aim, needs others:* the first independent implementation | a line in `ADOPTERS.md`; the vote of `GOVERNANCE.md` starts |

## 2028

| By | What | How to test it |
|---|---|---|
| 30 June | A second kind of business beside shops, such as a clinic's bookings, with its own profile, from a real one that uses it | the profile is in the specification, and `dcp check` knows it |
| 31 December | Post-quantum signatures beside Ed25519, if RFC 9421's registry has an ML-DSA algorithm by then | `rfc9421-vectors.json` has cases with both; a reader of today still takes the Ed25519 one |
| 31 December | *Aim, needs others:* three implementations, and the offer to a neutral home | the public offer, linked from `GOVERNANCE.md` |

## 2029

| By | What | How to test it |
|---|---|---|
| 31 December | A store built from the 2026 text alone still works | the vectors of 2026 pass unchanged against that year's SDKs |
| 31 December | What the big protocols have taken over is retired here in favour of theirs | the specification marks each such part, names what replaces it, and gives it at least a year |

## 2030

| By | What | How to test it |
|---|---|---|
| 31 December | *Aim, needs others:* decisions are made in the neutral home | the specification's address is no longer under `sefiddev` |
| 31 December | Whatever became of the aims above, what is useful here has gone into the protocols people use, and 1.x is still read, as promised until 31 December 2036 | the 2026 vectors, run against that year's SDKs |

**Not planned:** payment inside the chat, a DCP certificate or badge to buy, a token or coin, a central registry of stores.
