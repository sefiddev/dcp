package bridge

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// UCP's MCP binding (ucp.dev/2026-08-25 services/shopping/mcp.openrpc.json): MCP tools named as UCP's methods, each
// taking {meta, checkout | id | catalog}, answering the REST body as structuredContent. Stateless: no initialize is
// needed, and one is answered for clients that send it.

var ucpMCPTools = []map[string]any{
	{"name": "search_catalog", "description": "Search the store's catalog (UCP catalog_search).", "inputSchema": objSchema("meta", "catalog")},
	{"name": "lookup_catalog", "description": "Look up products by id (UCP catalog_lookup).", "inputSchema": objSchema("meta", "catalog")},
	{"name": "get_product", "description": "One product (UCP get_product).", "inputSchema": objSchema("meta", "catalog")},
	{"name": "create_checkout", "description": "A checkout; with the buyer and fulfillment it is ready in one call.", "inputSchema": objSchema("meta", "checkout")},
	{"name": "get_checkout", "description": "A checkout as it stands.", "inputSchema": objSchema("meta", "id")},
	{"name": "update_checkout", "description": "Change a checkout's lines, buyer or fulfillment.", "inputSchema": objSchema("meta", "id", "checkout")},
	{"name": "complete_checkout", "description": "Hand the buyer to the store: requires_escalation with continue_url.", "inputSchema": objSchema("meta", "id", "checkout")},
	{"name": "cancel_checkout", "description": "Cancel a checkout.", "inputSchema": objSchema("meta", "id")},
}

func objSchema(keys ...string) map[string]any {
	props := map[string]any{}
	for _, k := range keys {
		switch k {
		case "id":
			props[k] = map[string]any{"type": "string"}
		default:
			props[k] = map[string]any{"type": "object"}
		}
	}
	return map[string]any{"type": "object", "properties": props}
}

func (b *Bridge) ucpMCP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string `json:"name"`
			Arguments struct {
				ID       string          `json:"id"`
				Checkout json.RawMessage `json:"checkout"`
				Catalog  json.RawMessage `json:"catalog"`
			} `json:"arguments"`
		} `json:"params"`
	}
	rpc := func(v map[string]any) {
		v["jsonrpc"], v["id"] = "2.0", req.ID
		writeJSON(w, 200, v)
	}
	if err := readJSON(r, &req); err != nil {
		rpc(map[string]any{"error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}
	if strings.HasPrefix(req.Method, "notifications/") || len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted) // a notification gets no answer (JSON-RPC 2.0, bug 4763)
		return
	}
	switch req.Method {
	case "initialize":
		rpc(map[string]any{"result": map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "dcp-bridge (UCP over MCP)", "version": "1.0.0"}}})
		return
	case "server/discover": // MCP 2026-07-28 has no initialize: this is how it asks
		rpc(map[string]any{"result": map[string]any{"resultType": "complete", "supportedVersions": []string{"2026-07-28", "2025-11-25"}, "capabilities": map[string]any{"tools": map[string]any{}},
			"_meta": map[string]any{"io.modelcontextprotocol/serverInfo": map[string]any{"name": "dcp-bridge (UCP over MCP)", "version": "1.0.0"}}, "ttlMs": 3600_000, "cacheScope": "public"}})
		return
	case "tools/list":
		rpc(map[string]any{"result": map[string]any{"tools": ucpMCPTools}})
		return
	case "ping":
		rpc(map[string]any{"result": map[string]any{}})
		return
	case "tools/call":
	default:
		rpc(map[string]any{"error": map[string]any{"code": -32601, "message": "method not found"}})
		return
	}
	ctx := r.Context()
	a := req.Params.Arguments
	var out map[string]any
	var err error
	var c *Checkout
	switch req.Params.Name {
	case "search_catalog":
		var in struct {
			Query      string `json:"query"`
			Pagination struct {
				Limit int `json:"limit"`
			} `json:"pagination"`
		}
		_ = json.Unmarshal(a.Catalog, &in)
		var ps []Product
		if in.Query == "" {
			err = errors.Join(ErrInvalid, errors.New("catalog.query"))
		} else if ps, err = b.Search(ctx, in.Query, in.Pagination.Limit); err == nil {
			list := []any{}
			for _, p := range ps {
				list = append(list, ucpProduct(p))
			}
			out = map[string]any{"ucp": ucpEnv("success"), "products": list}
		}
	case "lookup_catalog", "get_product":
		var in struct {
			ID  string   `json:"id"`
			IDs []string `json:"ids"`
		}
		_ = json.Unmarshal(a.Catalog, &in)
		if req.Params.Name == "get_product" {
			var p *Product
			if p, err = b.Product(ctx, in.ID); err == nil {
				out = map[string]any{"ucp": ucpEnv("success"), "product": ucpProduct(*p)}
			}
			break
		}
		list := []any{}
		if len(in.IDs) == 0 || len(in.IDs) > 20 { // as the REST lookup: 1 to 20 (bugs 4762, 4772)
			err = errors.Join(ErrInvalid, errors.New("ids: 1 to 20"))
			break
		}
		once := map[string]bool{}
		for _, id := range in.IDs {
			if once[id] {
				continue
			}
			once[id] = true
			if p, e := b.Product(ctx, id); e == nil {
				list = append(list, ucpProduct(*p))
			} else if !errors.Is(e, ErrNotFound) {
				err = e
				break
			}
		}
		out = map[string]any{"ucp": ucpEnv("success"), "products": list}
	case "create_checkout", "update_checkout":
		var in ucpIn
		if len(a.Checkout) > 0 {
			if e := json.Unmarshal(a.Checkout, &in); e != nil {
				err = errors.Join(ErrInvalid, e)
				break
			}
		}
		if req.Params.Name == "create_checkout" {
			c, err = b.Create(ctx, in.input())
		} else {
			c, err = b.Update(ctx, a.ID, in.input())
		}
	case "get_checkout":
		c, err = b.Get(ctx, a.ID)
	case "complete_checkout":
		c, err = b.Complete(ctx, a.ID)
	case "cancel_checkout":
		c, err = b.Cancel(ctx, a.ID)
	default:
		rpc(map[string]any{"error": map[string]any{"code": -32602, "message": "unknown tool"}})
		return
	}
	if c != nil && err == nil {
		out = b.ucpCheckout(c)
	}
	isErr := false
	if err != nil {
		isErr = true
		out = map[string]any{"ucp": ucpEnv("error"), "messages": []any{map[string]any{"type": "error", "code": errCode(err), "severity": "recoverable", "content": err.Error()}}}
	}
	text, _ := json.Marshal(out)
	rpc(map[string]any{"result": map[string]any{"structuredContent": out, "content": []any{map[string]any{"type": "text", "text": string(text)}}, "isError": isErr}})
}

func errCode(err error) string {
	var se *StoreError
	switch {
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.As(err, &se):
		return se.Code
	case errors.Is(err, ErrInvalid):
		return "invalid"
	}
	return "unavailable"
}
