# DCP conformance

**Check a running shop** from the outside, with no account:

```bash
cd go && go run ./cmd/dcp check https://your-shop.example
```

What it looks at and what the levels mean is in the [specification, §11](../spec/dcp-1.0.md#11-conformance).

**Check an implementation in your own language** against these files. Every key and secret in them is made from a fixed, published seed and protects nothing.

| File | What it holds | Made by | Run by |
|---|---|---|---|
| `rfc9421-vectors.json` | the standard road (§4.0): 14 requests, one to take and 13 to refuse, each with the time it is read at and why; and RFC 9421's own Ed25519 example (B.2.6) | `go run ./cmd/dcp-vectors`, which signs by hand from the RFC's text, not with the library the SDK uses | Go, TypeScript, PHP |
| `news-vectors.json` | §15: signed envelopes to take and to refuse, and the exact shape each carrier gives one; RFC 8291's own Web Push example | `go run ./cmd/dcp-vectors` | Go (all of it); TypeScript and PHP (the envelopes and the plain webhook) |
| `json-vectors.json` | §4.6: JSON that must be refused, or brought to the same bytes | by hand | Go, TypeScript, PHP |
| `vectors.json` | the document's signature, canonical JSON, ETags, and the sealed road of Appendix C (handshakes and sealed messages) | `go run ./cmd/oa-vectors` | Go, TypeScript, PHP |

**Two SDKs against each other on the wire:** `ts-server.ts` and `php-server.php` are small shops made with the TypeScript and PHP SDKs; `go test -tags interop ./oa` in `go/` starts each and talks to it with the Go client.

One company wrote the specification, these files and the three SDKs. A fourth implementation by someone else that passes them would say more than all of ours: see [`ADOPTERS.md`](../ADOPTERS.md).
