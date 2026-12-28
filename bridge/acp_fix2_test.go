package bridge

import (
	"strings"
	"testing"
)

// bug 44: «incomplete» is ACP's not_ready_for_payment; bug 45: a key too long to keep is refused, never unguarded
func TestACPStatusAndLongKey(t *testing.T) {
	if acpStatus("incomplete") != "not_ready_for_payment" || acpStatus("requires_escalation") != "requires_escalation" {
		t.Fatal("status words")
	}
	w := newWorld(t, true)
	h := map[string]string{"Authorization": "Bearer acp-test-token", "API-Version": ACPVersion, "Idempotency-Key": strings.Repeat("k", 300)}
	body := map[string]any{"line_items": []any{map[string]any{"id": "b1", "quantity": 1}}}
	if st, _, _ := do(t, "POST", w.bridge.Base+"/checkout_sessions", body, h); st != 400 {
		t.Fatalf("long key: %d", st)
	}
}

// bug 41: the agent is told that delivery is chosen on the store's page, not left with a silent empty list
func TestACPSaysWhereDeliveryIsChosen(t *testing.T) {
	w := newWorld(t, true)
	out := w.bridge.acpSession(&Checkout{ID: "x", Status: "requires_escalation"})
	if !strings.Contains(jsonText(out["messages"]), "fulfillment_on_store_page") {
		t.Fatalf("messages: %v", out["messages"])
	}
}
