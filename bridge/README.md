# DCP bridge

A DCP store also answers agents that speak **UCP** (REST, 2026-08-25), **ACP** (2026-04-17) or **plain MCP**, without writing a line for them. The bridge is a DCP agent towards the store (its own identity, which the store pins like any agent) and a UCP, ACP and MCP server towards the outside agent.

```go
b := &bridge.Bridge{
	Client:   &oa.Client{Identity: id, AgentURL: "https://you.example/agent.json", PQ: "required", Pins: pins},
	Store:    "https://shop.example/.well-known/open-action.json",
	Base:     "https://you.example/bridge/shop.example",
	ACPToken: os.Getenv("ACP_TOKEN"), // ACP requires a bearer; "" turns ACP off
}
http.Handle("/bridge/shop.example/", http.StripPrefix("/bridge/shop.example", b.Handler()))
```

| Path under `Base` | What |
|---|---|
| `GET /.well-known/ucp` | the UCP business profile |
| `POST /ucp/v1/catalog/search`, `/lookup`, `/product` | UCP catalog: `products.search`, `products.get` |
| `/ucp/v1/checkout-sessions[/{id}[/complete\|/cancel]]` | UCP checkout |
| `/checkout_sessions[/{id}[/complete\|/cancel]]` | ACP checkout, with its bearer and `API-Version` |
| `/mcp` | plain MCP (Streamable HTTP, stateless): `search_products`, `get_product`, `create_checkout`, `update_checkout`, `get_checkout` |
| `/continue/{id}` | the buyer's page |

**How a purchase ends.** DCP never lets an agent pay. A checkout with the buyer's email or phone and an address becomes UCP's and ACP's own `requires_escalation`, with a `continue_url`. On that page the buyer types the sign-in code the store sends (the store's own `signin.start` and `signin.verify`), the bridge moves the guest cart to the buyer, adds the address, calls `checkout.start` and sends the buyer to the store's own pay link. When the store says the order is paid, the checkout is `completed`.

**What the store needs:** `products.search`, `products.get`, `cart.clear`, `cart.add` (with `items` when declared), `cart.merge`, `signin.start`, `signin.verify`, `addresses.add`, `checkout.start`, `orders.get` (spec §9.1).

**Two store shapes.** DCP's commerce profile (spec §9: `money@1`, `product@1`, `order@1` with a pay link) and `io.github.sefiddev/sefid-store`, which the stores connected to Sefid declare (plain prices with the currency on the cart, `{"products": [...]}`, an address in `{"fields"}`, `{"orderId", "payUrl"}`, sign-in by phone). A variant is `productId:variantId` on the UCP face. Tried on a real store, Ketab-e Jam, on 2026-12-11: 11 of 11 steps (`apps/core/cmd/bridgeprobe`; no sign-in code sent, no order made).

**Limits:** 64 kB a request; `Idempotency-Key` honoured for a day (another body with the same key is 409); 3 sign-in codes a checkout and 5 an hour for one email or phone; checkouts kept a day (`Sessions`, memory by default).

**Security, said plainly:** the outside agent gets its own protocol's protection, not DCP's, because the bridge is the TLS end of that side and reads what it carries. The road from the bridge to the store stays sealed. Run the bridge only for stores that asked for it: it fetches no address but the store's own.

Tests: `go test -race ./...` (a DCP store in memory; UCP, ACP and MCP journeys to the pay link, the page in Persian, the limits).
