// A UCP business at version 2026-08-25, over the shared store: discovery (/.well-known/ucp), the REST binding
// (checkout-sessions, catalog/product, orders) and the MCP binding (stateless JSON-RPC tools/call, structuredContent).
// Field names follow ucp.dev/latest/specification/shopping/{checkout,catalog,order}/{rest,mcp}/. Required headers are
// enforced as the spec states them: UCP-Agent and Request-Id on every request, Idempotency-Key on writes (cached 24 h,
// a changed body is 409), Content-Digest on every body; RFC 9421 request signatures are verified when the business is
// started with signing on (UCP lets a business choose; both are measured).
package main

import (
	"crypto/ecdsa"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

const ucpVersion = "2026-08-25"

type ucpServer struct {
	st       *Store
	origin   string // https://host:port
	signed   bool   // require RFC 9421 request signatures
	agentKey *ecdsa.PublicKey
	idemMu   sync.Mutex
	idem     map[string]idemEntry
}

type idemEntry struct {
	digest string
	status int
	body   []byte
}

func (u *ucpServer) envelope(status string) map[string]any {
	return map[string]any{"version": ucpVersion, "status": status}
}

func (u *ucpServer) profile() map[string]any {
	ver := func(spec, schema string) map[string]any {
		return map[string]any{"version": ucpVersion, "spec": "https://ucp.dev/" + ucpVersion + "/specification/" + spec, "schema": "https://ucp.dev/" + ucpVersion + "/schemas/" + schema}
	}
	return map[string]any{"ucp": map[string]any{
		"version": ucpVersion,
		"services": map[string]any{"dev.ucp.shopping": []any{
			map[string]any{"version": ucpVersion, "spec": "https://ucp.dev/" + ucpVersion + "/specification/overview", "transport": "rest", "schema": "https://ucp.dev/" + ucpVersion + "/services/shopping/rest.openapi.json", "endpoint": u.origin + "/ucp/v1"},
			map[string]any{"version": ucpVersion, "spec": "https://ucp.dev/" + ucpVersion + "/specification/overview", "transport": "mcp", "endpoint": u.origin + "/ucp/mcp"},
		}},
		"capabilities": map[string]any{
			"dev.ucp.shopping.checkout":       []any{ver("shopping/checkout", "shopping/checkout.json")},
			"dev.ucp.shopping.order":          []any{ver("shopping/order", "shopping/order.json")},
			"dev.ucp.shopping.catalog.lookup": []any{ver("shopping/catalog", "shopping/catalog.json")},
		},
		"payment_handlers": map[string]any{},
	}, "keys": []any{}}
}

func money(amount int64, cur string) map[string]any {
	return map[string]any{"amount": amount, "currency": cur}
}

func (u *ucpServer) checkoutJSON(c *Checkout) map[string]any {
	lines := []any{}
	var sub int64
	for _, l := range c.Lines {
		t := l.Unit * int64(l.Quantity)
		sub += t
		lines = append(lines, map[string]any{"id": l.ID, "item": map[string]any{"id": l.ProductID, "title": l.Title, "price": l.Unit}, "quantity": l.Quantity, "totals": []any{map[string]any{"type": "subtotal", "amount": t}}})
	}
	out := map[string]any{
		"ucp": u.envelope("success"), "id": c.ID, "status": c.Status, "currency": "EUR", "line_items": lines,
		"totals":   []any{map[string]any{"type": "subtotal", "amount": sub}, map[string]any{"type": "fulfillment", "amount": c.Shipping}, map[string]any{"type": "total", "amount": c.Total}},
		"messages": []any{}, "links": []any{map[string]any{"type": "terms_of_service", "url": u.origin + "/terms"}},
		"payment": map[string]any{"instruments": []any{}},
	}
	if c.Email != "" {
		out["buyer"] = map[string]any{"email": c.Email, "first_name": c.Name}
	}
	if c.OrderID != "" {
		out["order"] = map[string]any{"id": c.OrderID, "permalink_url": u.origin + "/orders/" + c.OrderID}
	}
	return out
}

func (u *ucpServer) productJSON(p Product) map[string]any {
	price := money(p.Price, p.Currency)
	avail := "in_stock"
	if p.Stock == 0 {
		avail = "out_of_stock"
	}
	return map[string]any{"id": p.ID, "title": p.Title, "description": p.Description, "price_range": map[string]any{"min": price, "max": price},
		"variants": []any{map[string]any{"id": p.ID, "title": p.Title, "price": price, "availability": avail, "inputs": []any{}}}}
}

func (u *ucpServer) orderJSON(o *Order) map[string]any {
	lines := []any{}
	for _, l := range o.Lines {
		lines = append(lines, map[string]any{"id": l.ID, "item": map[string]any{"id": l.ProductID, "title": l.Title, "price": l.Unit}, "quantity": map[string]any{"original": l.Quantity, "total": l.Quantity, "fulfilled": 0}, "totals": []any{map[string]any{"type": "subtotal", "amount": l.Unit * int64(l.Quantity)}}, "status": "processing"})
	}
	return map[string]any{"ucp": u.envelope("success"), "id": o.ID, "checkout_id": o.CheckoutID, "permalink_url": u.origin + "/orders/" + o.ID, "line_items": lines,
		"fulfillment": map[string]any{"expectations": []any{}, "events": []any{}}, "currency": "EUR", "totals": []any{map[string]any{"type": "total", "amount": o.Total}}}
}

func (u *ucpServer) notFound() map[string]any {
	return map[string]any{"ucp": u.envelope("error"), "messages": []any{map[string]any{"type": "error", "code": "not_found", "severity": "unrecoverable", "content": "Not found."}}}
}

// ---- the operations, shared by both bindings ----

type ucpLine struct {
	Item struct {
		ID string `json:"id"`
	} `json:"item"`
	Quantity int `json:"quantity"`
}

func (u *ucpServer) create(raw json.RawMessage) (int, any) {
	var in struct {
		LineItems []ucpLine `json:"line_items"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in.LineItems) == 0 {
		return 400, map[string]any{"ucp": u.envelope("error"), "messages": []any{map[string]any{"type": "error", "code": "missing", "severity": "recoverable", "content": "line_items"}}}
	}
	var w []Want
	for _, l := range in.LineItems {
		w = append(w, Want{l.Item.ID, l.Quantity})
	}
	c, err := u.st.CreateCheckout(w)
	if err != nil {
		return 200, u.notFound()
	}
	return 201, u.checkoutJSON(c)
}

func (u *ucpServer) update(id string, raw json.RawMessage) (int, any) {
	var in struct {
		Buyer struct {
			Email     string `json:"email"`
			FirstName string `json:"first_name"`
		} `json:"buyer"`
		Fulfillment struct {
			Methods []struct {
				Destinations []struct {
					Address string `json:"street_address"`
				} `json:"destinations"`
			} `json:"methods"`
		} `json:"fulfillment"`
	}
	_ = json.Unmarshal(raw, &in)
	addr := ""
	if len(in.Fulfillment.Methods) > 0 && len(in.Fulfillment.Methods[0].Destinations) > 0 {
		addr = in.Fulfillment.Methods[0].Destinations[0].Address
	}
	c, err := u.st.UpdateCheckout(id, in.Buyer.Email, in.Buyer.FirstName, addr)
	if err != nil {
		return 200, u.notFound()
	}
	return 200, u.checkoutJSON(c)
}

func (u *ucpServer) complete(id string, raw json.RawMessage) (int, any) {
	var in struct {
		Payment struct {
			Instruments []struct {
				Credential struct {
					Token string `json:"token"`
				} `json:"credential"`
			} `json:"instruments"`
		} `json:"payment"`
	}
	_ = json.Unmarshal(raw, &in)
	tok := ""
	if len(in.Payment.Instruments) > 0 {
		tok = in.Payment.Instruments[0].Credential.Token
	}
	c, _, err := u.st.Complete(id, tok)
	if err != nil {
		return 200, u.notFound()
	}
	return 200, u.checkoutJSON(c)
}

func (u *ucpServer) product(raw json.RawMessage) (int, any) {
	var in struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &in)
	p, ok := u.st.Get(in.ID)
	if !ok {
		return 200, u.notFound()
	}
	return 200, map[string]any{"ucp": u.envelope("success"), "product": u.productJSON(p), "messages": []any{}}
}

func (u *ucpServer) order(id string) (int, any) {
	o, ok := u.st.GetOrder(id)
	if !ok {
		return 200, u.notFound()
	}
	return 200, u.orderJSON(o)
}

// ---- REST ----

func (u *ucpServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/.well-known/ucp" {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		writeJSONStatus(w, 200, u.profile())
		return
	}
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("UCP-Agent") == "" || r.Header.Get("Request-Id") == "" {
		writeJSONStatus(w, 400, map[string]any{"ucp": u.envelope("error"), "messages": []any{map[string]any{"type": "error", "code": "missing", "content": "UCP-Agent and Request-Id are required"}}})
		return
	}
	if len(body) > 0 && r.Header.Get("Content-Digest") != contentDigest(body) {
		writeJSONStatus(w, 400, map[string]any{"code": "digest_mismatch"})
		return
	}
	if u.signed {
		if err := VerifyRequest(r, body, u.agentKey); err != nil {
			writeJSONStatus(w, 401, map[string]any{"code": err.Error()})
			return
		}
	}
	if r.URL.Path == "/ucp/mcp" {
		u.serveMCP(w, body)
		return
	}
	write := r.Method == http.MethodPost || r.Method == http.MethodPut
	key := r.Header.Get("Idempotency-Key")
	if write {
		if key == "" {
			writeJSONStatus(w, 400, map[string]any{"code": "missing", "content": "Idempotency-Key"})
			return
		}
		u.idemMu.Lock()
		e, seen := u.idem[key]
		u.idemMu.Unlock()
		if seen {
			if e.digest != contentDigest(body) {
				writeJSONStatus(w, 409, map[string]any{"code": "idempotency_conflict"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(e.status)
			_, _ = w.Write(e.body)
			return
		}
	}
	p := strings.TrimPrefix(r.URL.Path, "/ucp/v1")
	var status int
	var out any
	switch {
	case r.Method == http.MethodPost && p == "/checkout-sessions":
		status, out = u.create(body)
	case r.Method == http.MethodPost && p == "/catalog/product":
		status, out = u.product(body)
	case strings.HasPrefix(p, "/checkout-sessions/"):
		rest := strings.TrimPrefix(p, "/checkout-sessions/")
		id, action, _ := strings.Cut(rest, "/")
		switch {
		case r.Method == http.MethodGet && action == "":
			c, ok := u.st.GetCheckout(id)
			if !ok {
				status, out = 200, u.notFound()
			} else {
				status, out = 200, u.checkoutJSON(c)
			}
		case r.Method == http.MethodPut && action == "":
			status, out = u.update(id, body)
		case r.Method == http.MethodPost && action == "complete":
			status, out = u.complete(id, body)
		default:
			status, out = 404, map[string]any{"code": "not_found"}
		}
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/orders/"):
		status, out = u.order(strings.TrimPrefix(p, "/orders/"))
	default:
		status, out = 404, map[string]any{"code": "not_found"}
	}
	b, _ := json.Marshal(out)
	if write {
		u.idemMu.Lock()
		u.idem[key] = idemEntry{contentDigest(body), status, b}
		u.idemMu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// ---- MCP binding: stateless JSON-RPC 2.0, no initialize, the result's structuredContent is the REST body ----

func (u *ucpServer) serveMCP(w http.ResponseWriter, body []byte) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string `json:"name"`
			Arguments struct {
				Meta     map[string]any  `json:"meta"`
				ID       string          `json:"id"`
				Checkout json.RawMessage `json:"checkout"`
				Catalog  json.RawMessage `json:"catalog"`
			} `json:"arguments"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &req) != nil || req.Method != "tools/call" {
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32600, "message": "invalid request"}})
		return
	}
	a := req.Params.Arguments
	if _, ok := a.Meta["ucp-agent"]; !ok {
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": "meta.ucp-agent is required"}})
		return
	}
	var out any
	switch req.Params.Name {
	case "create_checkout":
		_, out = u.create(a.Checkout)
	case "get_checkout":
		if c, ok := u.st.GetCheckout(a.ID); ok {
			out = u.checkoutJSON(c)
		} else {
			out = u.notFound()
		}
	case "update_checkout":
		_, out = u.update(a.ID, a.Checkout)
	case "complete_checkout":
		_, out = u.complete(a.ID, a.Checkout)
	case "get_product":
		_, out = u.product(a.Catalog)
	default:
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unknown tool"}})
		return
	}
	text, _ := json.Marshal(out)
	writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"structuredContent": out, "content": []any{map[string]any{"type": "text", "text": string(text)}}}})
}

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
