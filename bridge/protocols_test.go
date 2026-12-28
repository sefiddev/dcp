package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

// Every door of one DCP store at once (Soroush 2026-12-12: «خروجی mcp/ucp/acp و سایر پروتکل‌هارو یکجا بدیم»): the
// index lists them, UCP's profile names its three transports, UCP over MCP takes its OpenRPC tool names, and UCP over
// A2A reads an Agent Card and structured actions in DataParts, with a messageId answered once.
func TestEveryDoor(t *testing.T) {
	w := newWorld(t, true)
	base := w.bridge.Base
	st, idx, _ := do(t, "GET", base+"/", nil, nil)
	pr := idx["protocols"].(map[string]any)
	if st != 200 || pr["mcp"] != base+"/mcp" || pr["ucp"].(map[string]any)["mcp"] != base+"/ucp/mcp" || pr["acp"] == nil || pr["dcp"] != w.bridge.Store {
		t.Fatalf("index: %d %v", st, idx)
	}
	_, prof, _ := do(t, "GET", base+"/.well-known/ucp", nil, nil)
	var transports []string
	for _, s := range prof["ucp"].(map[string]any)["services"].(map[string]any)["dev.ucp.shopping"].([]any) {
		transports = append(transports, s.(map[string]any)["transport"].(string))
	}
	if strings.Join(transports, ",") != "rest,mcp,a2a" {
		t.Fatalf("UCP transports %v", transports)
	}

	// UCP over MCP
	mcpCall := func(name string, args map[string]any) map[string]any {
		_, r, _ := do(t, "POST", base+"/ucp/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}, nil)
		res, _ := r["result"].(map[string]any)
		if res == nil {
			t.Fatalf("%s: %v", name, r)
		}
		return res
	}
	_, tl, _ := do(t, "POST", base+"/ucp/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	if n := len(tl["result"].(map[string]any)["tools"].([]any)); n != 8 {
		t.Fatalf("UCP MCP tools: %d", n)
	}
	meta := map[string]any{"ucp-agent": map[string]any{"profile": "https://agent.example/profile.json"}}
	if res := mcpCall("search_catalog", map[string]any{"meta": meta, "catalog": map[string]any{"query": "book"}}); len(res["structuredContent"].(map[string]any)["products"].([]any)) != 2 {
		t.Fatalf("search_catalog: %v", res)
	}
	res := mcpCall("create_checkout", map[string]any{"meta": meta, "checkout": map[string]any{
		"line_items":  []any{map[string]any{"item": map[string]any{"id": "b1"}, "quantity": 1}},
		"buyer":       map[string]any{"email": "buyer@example.com"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran"}}}}}}})
	co := res["structuredContent"].(map[string]any)
	if co["status"] != "requires_escalation" || co["continue_url"] == nil {
		t.Fatalf("create_checkout: %v", co)
	}
	if r := mcpCall("get_product", map[string]any{"meta": meta, "catalog": map[string]any{"id": "nope"}}); r["isError"] != true {
		t.Fatalf("unknown product: %v", r)
	}

	// UCP over A2A
	_, card, _ := do(t, "GET", base+"/.well-known/agent-card.json", nil, nil)
	ext := card["capabilities"].(map[string]any)["extensions"].([]any)[0].(map[string]any)
	if card["url"] != base+"/a2a" || ext["uri"] != UCPA2AExtension {
		t.Fatalf("agent card: %v", card)
	}
	ctxID := "ctx-1" // a name the bridge never gave: it answers with a context of its own, which the agent keeps
	send := func(msgID string, data map[string]any) map[string]any {
		parts := []any{map[string]any{"kind": "text", "text": "hello"}}
		if data != nil {
			parts = []any{map[string]any{"kind": "data", "data": data}}
		}
		_, r, _ := do(t, "POST", base+"/a2a", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "message/send", "params": map[string]any{"message": map[string]any{
			"role": "user", "kind": "message", "messageId": msgID, "contextId": ctxID, "parts": parts}}}, nil)
		res := r["result"].(map[string]any)
		ctxID = res["contextId"].(string)
		return res
	}
	checkout := func(m map[string]any) map[string]any {
		return m["parts"].([]any)[0].(map[string]any)["data"].(map[string]any)["a2a.ucp.checkout"].(map[string]any)
	}
	if m := send("m0", nil); !strings.Contains(m["parts"].([]any)[0].(map[string]any)["text"].(string), "add_to_checkout") {
		t.Fatalf("text-only message: %v", m)
	}
	c1 := checkout(send("m1", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1}))
	c2 := checkout(send("m2", map[string]any{"action": "add_to_checkout", "product_id": "b2", "quantity": 2}))
	if c1["id"] != c2["id"] || len(c2["line_items"].([]any)) != 2 {
		t.Fatalf("one context, one checkout: %v / %v", c1["id"], c2)
	}
	again := checkout(send("m2", map[string]any{"action": "add_to_checkout", "product_id": "b2", "quantity": 2}))
	if b1, _ := json.Marshal(again); !strings.Contains(string(b1), `"quantity":2`) || len(again["line_items"].([]any)) != 2 {
		t.Fatalf("a repeated messageId changed the checkout: %v", again)
	}
	c3 := checkout(send("m3", map[string]any{"action": "update_checkout", "buyer": map[string]any{"email": "buyer@example.com"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran"}}}}}}))
	if c3["status"] != "requires_escalation" {
		t.Fatalf("update over A2A: %v", c3)
	}
	c4 := checkout(send("m4", map[string]any{"action": "complete_checkout"}))
	if c4["status"] != "requires_escalation" || !strings.Contains(c4["continue_url"].(string), "/continue/") {
		t.Fatalf("complete over A2A: %v", c4)
	}
}
