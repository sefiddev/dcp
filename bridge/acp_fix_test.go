package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

// bugs 35, 36, 38, 39, 40: ACP's bearer scheme, its discovery, a payment it cannot take, and a canceled checkout
func TestACPFixes(t *testing.T) {
	w := newWorld(t, true)
	base := w.bridge.Base
	body := map[string]any{"currency": "irt", "line_items": []any{map[string]any{"id": "b1", "quantity": 1}},
		"buyer":               map[string]any{"email": "buyer@example.com", "first_name": "Sam"},
		"fulfillment_details": map[string]any{"address": map[string]any{"name": "Sam", "line_one": "1 Main St", "city": "Tehran", "country": "IR", "postal_code": "1234567890"}}}
	h := func(authz, key string) map[string]string {
		return map[string]string{"Authorization": authz, "API-Version": ACPVersion, "Idempotency-Key": key}
	}
	// a bare token without the scheme is refused, with the challenge
	st, _, hdr := do(t, "POST", base+"/checkout_sessions", body, h("acp-test-token", "k0"))
	if st != 401 || !strings.HasPrefix(hdr.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("bare token: %d %q", st, hdr.Get("WWW-Authenticate"))
	}
	// the scheme in any case
	st, s, _ := do(t, "POST", base+"/checkout_sessions", body, h("bearer acp-test-token", "k1"))
	if st != 201 {
		t.Fatalf("lowercase scheme: %d %v", st, s)
	}
	id := s["id"].(string)
	// a payment credential is not taken, and the answer says so
	st, s, _ = do(t, "POST", base+"/checkout_sessions/"+id+"/complete", map[string]any{"payment_data": map[string]any{"token": "tok_x"}}, h("Bearer acp-test-token", "k2"))
	if st != 200 || !strings.Contains(strings.ToLower(jsonText(s["messages"])), "payment_not_accepted") {
		t.Fatalf("payment_data: %d %v", st, s)
	}
	// canceled cannot be completed
	do(t, "POST", base+"/checkout_sessions/"+id+"/cancel", map[string]any{}, h("Bearer acp-test-token", "k3"))
	if st, s, _ = do(t, "POST", base+"/checkout_sessions/"+id+"/complete", map[string]any{}, h("Bearer acp-test-token", "k4")); st == 200 {
		t.Fatalf("complete after cancel: %d %v", st, s)
	}
	// discovery
	if st, d, _ := do(t, "GET", base+"/.well-known/acp.json", nil, nil); st != 200 || d["api_base_url"] != base {
		t.Fatalf("discovery: %d %v", st, d)
	}
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
