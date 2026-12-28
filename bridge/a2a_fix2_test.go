package bridge

import (
	"encoding/json"
	"errors"
	"testing"
)

// bugs 11, 15: a message with no messageId, or one in the agent's role, is refused before it does anything
func TestA2ARefusesNoMessageIDAndAgentRole(t *testing.T) {
	base := newWorld(t, true).bridge.Base
	for _, msg := range []map[string]any{
		{"role": "user", "kind": "message", "parts": []any{map[string]any{"kind": "data", "data": map[string]any{"action": "add_to_checkout", "product_id": "b1"}}}},
		{"role": "agent", "kind": "message", "messageId": "r1", "parts": []any{map[string]any{"kind": "data", "data": map[string]any{"action": "add_to_checkout", "product_id": "b1"}}}},
	} {
		_, r, _ := do(t, "POST", base+"/a2a", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "message/send", "params": map[string]any{"message": msg}}, nil)
		if r["error"] == nil || r["result"] != nil {
			t.Fatalf("accepted %v: %v", msg, r)
		}
	}
}

// bug 16: an error no retry can fix says so
func TestA2ASeverity(t *testing.T) {
	if a2aSeverity(ErrNotFound) != "unrecoverable" || a2aSeverity(errors.Join(ErrInvalid, errors.New("quantity"))) != "unrecoverable" {
		t.Fatal("not found and malformed must be unrecoverable")
	}
	if a2aSeverity(ErrUnavailable) != "recoverable" {
		t.Fatal("a store that did not answer is recoverable")
	}
}

// bug 14: a cart line's variant stays in its product id, so rebuilding the cart from the lines keeps the variant
func TestCartLineKeepsVariant(t *testing.T) {
	c := &Checkout{}
	data := json.RawMessage(`{"lines":[{"lineId":"l1","productId":"bk1","variationId":"bk1-hard","quantity":1,"price":{"amount":1},"total":{"amount":1}},{"lineId":"l2","productId":"bk2","variantId":"red","quantity":1},{"lineId":"l3","productId":"bk3","variationId":"0","quantity":1}],"total":{"amount":1,"currency":"IRT"}}`)
	if err := copyCart(c, data); err != nil {
		t.Fatal(err)
	}
	if c.Lines[0].ProductID != "bk1:bk1-hard" || c.Lines[1].ProductID != "bk2:red" || c.Lines[2].ProductID != "bk3" {
		t.Fatalf("lines: %+v", c.Lines)
	}
}
