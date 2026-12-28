package bridge

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/sefiddev/dcp/go/oa"
)

// Bug numbers are the lines of notes/bug-numbers.md in the private findings folder.
type a2aT struct {
	t    *testing.T
	base string
}

func (a a2aT) send(ctxID, msgID string, data map[string]any) (string, map[string]any) {
	_, r, _ := do(a.t, "POST", a.base+"/a2a", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "message/send", "params": map[string]any{"message": map[string]any{
		"role": "user", "kind": "message", "messageId": msgID, "contextId": ctxID, "parts": []any{map[string]any{"kind": "data", "data": data}}}}}, nil)
	res := r["result"].(map[string]any)
	return res["contextId"].(string), res["parts"].([]any)[0].(map[string]any)["data"].(map[string]any)["a2a.ucp.checkout"].(map[string]any)
}

func isErr(c map[string]any) bool { return c["ucp"].(map[string]any)["status"] == "error" }

// bugs 1, 10: a quantity that is not a whole number from 1 to 1000 is refused, never read as 1 or a subtraction
func TestA2AQuantityChecked(t *testing.T) {
	a := a2aT{t, newWorld(t, true).bridge.Base}
	ctx, _ := a.send("", "q0", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1})
	for i, q := range []any{-5, 0, "3", 1.5, 5000} {
		if _, c := a.send(ctx, "q"+string(rune('a'+i)), map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": q}); !isErr(c) {
			t.Fatalf("quantity %v accepted: %v", q, c)
		}
	}
	if _, c := a.send(ctx, "u1", map[string]any{"action": "update_checkout", "buyer": "not an object"}); !isErr(c) {
		t.Fatalf("malformed buyer accepted: %v", c)
	}
}

// bugs 6, 7, 9: a guessed contextId or another context's messageId reaches nothing of someone else's
func TestA2AContextIsolation(t *testing.T) {
	a := a2aT{t, newWorld(t, true).bridge.Base}
	mine, c := a.send("ctx-1", "m1", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1})
	if mine == "ctx-1" || isErr(c) {
		t.Fatalf("the bridge kept a caller-chosen context: %s %v", mine, c)
	}
	other, g := a.send("ctx-1", "x1", map[string]any{"action": "get_checkout"})
	if other == mine || !isErr(g) {
		t.Fatalf("a stranger naming ctx-1 read the checkout: %v", g)
	}
	if _, r := a.send(other, "m1", map[string]any{"action": "get_checkout"}); r["id"] == c["id"] {
		t.Fatalf("another context replayed m1's answer: %v", r)
	}
}

// bug 5: after cancel, the next add in the same context starts a new checkout
func TestA2AAddAfterCancel(t *testing.T) {
	a := a2aT{t, newWorld(t, true).bridge.Base}
	ctx, c1 := a.send("", "a1", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1})
	a.send(ctx, "a2", map[string]any{"action": "cancel_checkout"})
	_, c2 := a.send(ctx, "a3", map[string]any{"action": "add_to_checkout", "product_id": "b2", "quantity": 1})
	if isErr(c2) || c2["id"] == c1["id"] {
		t.Fatalf("add after cancel: %v", c2)
	}
}

// bug 8: an error answer is not kept; the same messageId runs again once the cause is fixed
func TestA2AErrorNotReplayed(t *testing.T) {
	a := a2aT{t, newWorld(t, true).bridge.Base}
	ctx, _ := a.send("", "e0", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1})
	if _, c := a.send(ctx, "e1", map[string]any{"action": "complete_checkout"}); !isErr(c) {
		t.Fatalf("complete without buyer: %v", c)
	}
	a.send(ctx, "e2", map[string]any{"action": "update_checkout", "buyer": map[string]any{"email": "buyer@example.com"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran"}}}}}})
	if _, c := a.send(ctx, "e1", map[string]any{"action": "complete_checkout"}); isErr(c) {
		t.Fatalf("the error was replayed: %v", c)
	}
}

// bugs 2, 3: the same message sent twice at once adds once; two adds at once both land
func TestA2AConcurrentAdds(t *testing.T) {
	a := a2aT{t, newWorld(t, true).bridge.Base}
	ctx, _ := a.send("", "c0", map[string]any{"action": "add_to_checkout", "product_id": "b1", "quantity": 1})
	var wg sync.WaitGroup
	for _, m := range []struct{ id, p string }{{"c1", "b2"}, {"c1", "b2"}, {"c2", "b1"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.send(ctx, m.id, map[string]any{"action": "add_to_checkout", "product_id": m.p, "quantity": 1})
		}()
	}
	wg.Wait()
	_, c := a.send(ctx, "c9", map[string]any{"action": "get_checkout"})
	q := map[string]float64{}
	for _, l := range c["line_items"].([]any) {
		m := l.(map[string]any)
		q[m["id"].(string)] = m["quantity"].(float64)
	}
	if q["b1"] != 2 || q["b2"] != 1 {
		t.Fatalf("concurrent adds: %v", q)
	}
}

// bug 9: a canceled checkout's page cannot place an order
func TestPlaceRefusesCanceled(t *testing.T) {
	w := newWorld(t, true)
	if _, err := w.bridge.Place(context.Background(), &Checkout{ID: "x", Status: "canceled", Who: &oa.Claims{Phone: "+989120000000"}}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("place on canceled: %v", err)
	}
}
