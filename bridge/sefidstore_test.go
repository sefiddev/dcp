package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// A store in Sefid's store profile, the shape an online bookshop answered on 2026-12-11 (bridgeprobe): plain prices in toman
// with the currency on the cart, {"products": [...]} from products.get, «name» on cart lines, {"fields"} for an
// address, {"orderId", "payUrl"} from checkout.start, {"ok", "identity"} from signin.verify, phone sign-in only.
// Fails before profile.go: every price came back 0 with no currency, products.get found nothing.
func TestSefidStoreProfile(t *testing.T) {
	var mu sync.Mutex
	carts := map[string][]map[string]any{}
	paidOrders := map[string]bool{}
	var gotAddr, gotStart, gotAdd map[string]any
	book := map[string]any{"id": "bk1", "title": "حافظ", "price": 1050000, "salePrice": 840000, "inStock": true, "url": "https://shop.example/bk1",
		"variations": []any{map[string]any{"id": "bk1-hard", "attributes": map[string]any{"جلد": "سخت"}, "price": 1200000, "inStock": true}}}
	who := func(c *oa.Call) string {
		if c.Identity != nil {
			return c.Identity.Phone
		}
		return c.Guest
	}
	cart := func(k string) map[string]any {
		var total int64
		lines := []any{}
		for _, l := range carts[k] {
			lines = append(lines, l)
			total += l["total"].(int64)
		}
		return map[string]any{"guest": true, "lines": lines, "total": total, "currency": "IRT"}
	}
	args := func(c *oa.Call) map[string]any { m := map[string]any{}; _ = json.Unmarshal(c.Args, &m); return m }
	done := func(v any) (*oa.CallResult, error) { return oa.Answer(oa.Done("", v)), nil }
	tool := func(name string, h func(*oa.Call) (*oa.CallResult, error)) oa.Tool {
		return oa.Tool{Def: oa.ToolDef{Name: name}, Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
			mu.Lock()
			defer mu.Unlock()
			return h(c)
		}}
	}
	tools := []oa.Tool{
		tool("products.search", func(*oa.Call) (*oa.CallResult, error) { return done(map[string]any{"products": []any{book}}) }),
		tool("products.get", func(c *oa.Call) (*oa.CallResult, error) {
			if args(c)["id"] != "bk1" {
				return done(map[string]any{"products": []any{}})
			}
			return done(map[string]any{"products": []any{book}})
		}),
		tool("cart.get", func(c *oa.Call) (*oa.CallResult, error) { return done(cart(who(c))) }),
		tool("cart.clear", func(c *oa.Call) (*oa.CallResult, error) { carts[who(c)] = nil; return done(cart(who(c))) }),
		tool("cart.add", func(c *oa.Call) (*oa.CallResult, error) {
			a := args(c)
			gotAdd = a
			q := int64(a["quantity"].(float64))
			carts[who(c)] = append(carts[who(c)], map[string]any{"lineId": "l1", "productId": a["productId"], "name": "حافظ", "quantity": q, "price": int64(840000), "total": 840000 * q})
			return done(cart(who(c)))
		}),
		tool("cart.merge", func(c *oa.Call) (*oa.CallResult, error) {
			g := args(c)["guest"].(string)
			carts[who(c)] = append(carts[who(c)], carts[g]...)
			carts[g] = nil
			out := cart(who(c))
			out["merged"] = true
			return done(out)
		}),
		tool("signin.start", func(c *oa.Call) (*oa.CallResult, error) {
			if _, ok := args(c)["phone"]; !ok {
				return done(map[string]any{"ok": false, "error": "bad_phone"})
			}
			return done(map[string]any{"ok": true, "digits": 5})
		}),
		tool("signin.verify", func(c *oa.Call) (*oa.CallResult, error) {
			a := args(c)
			if a["code"] != "12345" {
				return done(map[string]any{"ok": false, "error": "bad_code"})
			}
			return done(map[string]any{"ok": true, "identity": map[string]any{"phone": a["phone"], "externalId": "wp-7"}})
		}),
		tool("addresses.add", func(c *oa.Call) (*oa.CallResult, error) {
			gotAddr = args(c)
			f := gotAddr["fields"].(map[string]any)
			return done(map[string]any{"addresses": []any{map[string]any{"id": "ad1", "city": f["city"], "address": f["address"]}}})
		}),
		tool("checkout.start", func(c *oa.Call) (*oa.CallResult, error) {
			gotStart = args(c)
			return done(map[string]any{"orderId": "1001", "total": 870000, "currency": "IRT", "payUrl": "https://shop.example/pay/1001"})
		}),
		tool("orders.get", func(c *oa.Call) (*oa.CallResult, error) {
			st := "pending"
			if paidOrders[args(c)["id"].(string)] {
				st = "processing"
			}
			return done(map[string]any{"orders": []any{map[string]any{"number": "1001", "status": st, "total": 870000, "currency": "IRT"}}})
		}),
	}
	bizID, _ := oacrypto.NewIdentity(true)
	kem, _ := oacrypto.NewKEMKey(true)
	agentID, _ := oacrypto.NewIdentity(true)
	mux := http.NewServeMux()
	store := httptest.NewServer(mux)
	defer store.Close()
	agentURL := store.URL + "/agent.json"
	srv := &oa.Server{Doc: oa.Document{Name: "Ketab", Endpoint: store.URL + "/oa", Profiles: []string{SefidStore}}, Host: store.Listener.Addr().String(), Identity: bizID,
		KEMs: map[string]*oacrypto.KEMKey{"k": kem}, SignKID: "s", Agents: oa.StaticAgents{agentURL: {Sign: agentID.Public(), PQ: "required", Hybrid: true}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Tools: tools}
	mux.Handle("/oa", srv)
	mux.HandleFunc(oa.WellKnown, srv.ServeDiscovery)
	pub := http.NewServeMux()
	front := httptest.NewServer(pub)
	defer front.Close()
	b := &Bridge{Client: &oa.Client{Identity: agentID, AgentURL: agentURL, PQ: "required", Pins: &oa.MemoryPins{}, HTTP: store.Client()}, Store: store.URL + oa.WellKnown, Base: front.URL + "/b", PollEvery: -1}
	pub.Handle("/b/", http.StripPrefix("/b", b.Handler()))
	w := &world{bridge: b, srv: front}
	ctx := context.Background()

	// the catalog, priced in the store's currency read from its cart
	st, res, _ := do(t, "POST", b.Base+"/ucp/v1/catalog/search", map[string]any{"query": "حافظ"}, ucpH)
	p0 := res["products"].([]any)[0].(map[string]any)
	pr := p0["price_range"].(map[string]any)
	if st != 200 || pr["min"].(map[string]any)["amount"] != float64(840000) || pr["min"].(map[string]any)["currency"] != "IRT" || pr["max"].(map[string]any)["amount"] != float64(1200000) {
		t.Fatalf("search: %d %v", st, p0)
	}
	if vs := p0["variants"].([]any); len(vs) != 2 || vs[1].(map[string]any)["id"] != "bk1:bk1-hard" {
		t.Fatalf("variants: %v", vs)
	}
	if p, err := b.Product(ctx, "bk1"); err != nil || p.Effective().Amount != 840000 || p.Effective().Currency != "IRT" || len(p.Variants) != 1 {
		t.Fatalf("product: %+v %v", p, err)
	}
	if _, err := b.Product(ctx, "nope"); err != ErrNotFound {
		t.Fatalf("no product: %v", err)
	}
	// a checkout in one call, the page asks for a phone, a wrong code, the right one, the store's pay link
	h := map[string]string{"Idempotency-Key": "s-1"}
	st, co, _ := do(t, "POST", b.Base+"/ucp/v1/checkout-sessions", map[string]any{"line_items": []any{map[string]any{"item": map[string]any{"id": "bk1"}, "quantity": 1}},
		"buyer":       map[string]any{"phone_number": "09120000000", "first_name": "سام"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"destinations": []any{map[string]any{"street_address": "خیابان یک", "address_locality": "تهران"}}}}}}, h)
	if st != 201 || co["status"] != "requires_escalation" || co["currency"] != "IRT" || co["totals"].([]any)[1].(map[string]any)["amount"] != float64(840000) {
		t.Fatalf("checkout: %d %v", st, co)
	}
	c, _ := b.Get(ctx, co["id"].(string))
	if _, err := b.SendCode(ctx, c, "buyer@example.com"); err == nil || !strings.Contains(err.Error(), "by phone") {
		t.Fatalf("an email to a phone-only store: %v", err)
	}
	pay := finishOnPageCode(t, w, b.ContinueURL(c.ID), "09120000000", "12345")
	if pay != "https://shop.example/pay/1001" {
		t.Fatalf("pay link %q", pay)
	}
	if f := gotAddr["fields"].(map[string]any); f["address"] != "خیابان یک" || f["city"] != "تهران" || f["recipient"] != "سام" {
		t.Fatalf("address sent: %v", gotAddr)
	}
	if gotStart["addressId"] != "ad1" || !strings.HasPrefix(gotStart["sefidConversation"].(string), "dcp-bridge-") {
		t.Fatalf("checkout.start sent: %v", gotStart)
	}
	c, _ = b.Get(ctx, c.ID)
	if c.Status != "complete_in_progress" || c.Order != "1001" || c.Total != 870000 || c.Who == nil || c.Who.Sub != "wp-7" {
		t.Fatalf("after the page: %+v", c)
	}
	mu.Lock()
	paidOrders["1001"] = true
	mu.Unlock()
	if c, _ = b.Get(ctx, c.ID); c.Status != "completed" {
		t.Fatalf("after paying: %s", c.Status)
	}
	// a variant as UCP names it reaches the store as its own productId and variationId
	if _, err := b.Create(ctx, Input{Items: []Want{{"bk1:bk1-hard", 1}}}); err != nil {
		t.Fatal(err)
	}
	if gotAdd["productId"] != "bk1" || gotAdd["variationId"] != "bk1-hard" {
		t.Fatalf("variant sent as %v", gotAdd)
	}
	_ = time.Second
}
