package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// shop is a DCP store with the commerce profile's tools (spec §9.1), in memory: two products, guest and signed-in
// carts, the code 1234, addresses, a checkout with a pay link, and an order that becomes paid when told.
type shop struct {
	mu     sync.Mutex
	carts  map[string][]map[string]any // by guest handle or by phone/email
	addrs  map[string][]map[string]any
	orders map[string]string // id → status
	codes  int
	items  bool // takes «items» in cart.add
}

var catalog = map[string]map[string]any{
	"b1": {"id": "b1", "title": "Book one", "price": map[string]any{"amount": 120000, "currency": "IRT"}, "inStock": true, "url": "https://shop.example/b1"},
	"b2": {"id": "b2", "title": "Book two", "price": map[string]any{"amount": 80000, "currency": "IRT"}, "salePrice": map[string]any{"amount": 70000, "currency": "IRT"}, "inStock": true},
}

func (s *shop) who(c *oa.Call) string {
	if c.Identity != nil {
		if c.Identity.Phone != "" {
			return c.Identity.Phone
		}
		return c.Identity.Email
	}
	return c.Guest
}

func (s *shop) cart(key string) map[string]any {
	lines, total := []any{}, int64(0)
	for _, l := range s.carts[key] {
		lines = append(lines, l)
		total += l["total"].(map[string]any)["amount"].(int64)
	}
	return map[string]any{"rev": 1, "lines": lines, "total": map[string]any{"amount": total, "currency": "IRT"}}
}

func (s *shop) add(key, id string, q int) bool {
	p, ok := catalog[id]
	if !ok {
		return false
	}
	unit := p["price"].(map[string]any)["amount"].(int)
	if sp, ok := p["salePrice"].(map[string]any); ok {
		unit = sp["amount"].(int)
	}
	s.carts[key] = append(s.carts[key], map[string]any{"lineId": id, "productId": id, "title": p["title"], "quantity": q,
		"price": map[string]any{"amount": int64(unit), "currency": "IRT"}, "total": map[string]any{"amount": int64(unit) * int64(q), "currency": "IRT"}})
	return true
}

func (s *shop) tools() []oa.Tool {
	done := func(v any) (*oa.CallResult, error) { return oa.Answer(oa.Done("", v)), nil }
	arg := func(c *oa.Call) map[string]any { m := map[string]any{}; _ = json.Unmarshal(c.Args, &m); return m }
	tool := func(name string, h func(*oa.Call) (*oa.CallResult, error)) oa.Tool {
		def := oa.ToolDef{Name: name}
		if name == "cart.add" && s.items {
			def.InputSchema = json.RawMessage(`{"type":"object","properties":{"productId":{"type":"string"},"quantity":{"type":"integer"},"items":{"type":"array"}}}`)
		}
		return oa.Tool{Def: def, Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return h(c)
		}}
	}
	return []oa.Tool{
		tool("products.search", func(c *oa.Call) (*oa.CallResult, error) {
			q := strings.ToLower(arg(c)["q"].(string))
			out := []any{}
			for _, id := range []string{"b1", "b2"} {
				if strings.Contains(strings.ToLower(catalog[id]["title"].(string)), q) {
					out = append(out, catalog[id])
				}
			}
			return done(map[string]any{"products": out})
		}),
		tool("products.get", func(c *oa.Call) (*oa.CallResult, error) {
			p, ok := catalog[arg(c)["id"].(string)]
			if !ok {
				return oa.Answer(oa.Refused(oa.ReasonInvalid, "no such product")), nil
			}
			return done(p)
		}),
		tool("cart.clear", func(c *oa.Call) (*oa.CallResult, error) { s.carts[s.who(c)] = nil; return done(s.cart(s.who(c))) }),
		tool("cart.add", func(c *oa.Call) (*oa.CallResult, error) {
			a := arg(c)
			if items, ok := a["items"].([]any); ok {
				if !s.items {
					return oa.Answer(oa.Refused(oa.ReasonInvalid, "items is not taken")), nil
				}
				for _, it := range items {
					m := it.(map[string]any)
					if !s.add(s.who(c), m["productId"].(string), int(m["quantity"].(float64))) {
						return oa.Answer(oa.Refused(oa.ReasonUnavailable, "no such product")), nil
					}
				}
				return done(s.cart(s.who(c)))
			}
			if !s.add(s.who(c), a["productId"].(string), int(a["quantity"].(float64))) {
				return oa.Answer(oa.Refused(oa.ReasonUnavailable, "no such product")), nil
			}
			return done(s.cart(s.who(c)))
		}),
		tool("cart.merge", func(c *oa.Call) (*oa.CallResult, error) {
			if c.Identity == nil {
				return oa.Answer(oa.Needs(oa.ReasonSignin, "sign in", nil)), nil
			}
			g := arg(c)["guest"].(string)
			s.carts[s.who(c)] = append(s.carts[s.who(c)], s.carts[g]...)
			s.carts[g] = nil
			return done(s.cart(s.who(c)))
		}),
		tool("signin.start", func(c *oa.Call) (*oa.CallResult, error) { s.codes++; return done(map[string]any{"digits": 4}) }),
		tool("signin.verify", func(c *oa.Call) (*oa.CallResult, error) {
			a := arg(c)
			if a["code"] != "1234" {
				return oa.Answer(oa.Refused(oa.ReasonInvalid, "wrong code")), nil
			}
			return done(map[string]any{"sub": "u-1", "phone": a["phone"], "email": a["email"]})
		}),
		tool("addresses.add", func(c *oa.Call) (*oa.CallResult, error) {
			if c.Identity == nil {
				return oa.Answer(oa.Needs(oa.ReasonSignin, "sign in", nil)), nil
			}
			a := arg(c)
			a["id"] = "a" + string(rune('0'+len(s.addrs[s.who(c)])))
			s.addrs[s.who(c)] = append(s.addrs[s.who(c)], a)
			out := []any{}
			for _, x := range s.addrs[s.who(c)] {
				out = append(out, x)
			}
			return done(map[string]any{"addresses": out})
		}),
		tool("checkout.start", func(c *oa.Call) (*oa.CallResult, error) {
			if c.Identity == nil {
				return oa.Answer(oa.Needs(oa.ReasonSignin, "sign in", nil)), nil
			}
			if len(s.carts[s.who(c)]) == 0 {
				return oa.Answer(oa.Refused(oa.ReasonInvalid, "empty cart")), nil
			}
			id := "o" + string(rune('0'+len(s.orders)+1))
			s.orders[id] = "pending"
			total := s.cart(s.who(c))["total"].(map[string]any)["amount"].(int64) + 30000
			return done(map[string]any{"id": id, "number": id, "status": "pending", "date": "2026-12-11", "total": map[string]any{"amount": total, "currency": "IRT"},
				"links": []any{map[string]any{"url": "https://shop.example/pay/" + id, "label": "Pay", "kind": "pay"}}})
		}),
		tool("orders.get", func(c *oa.Call) (*oa.CallResult, error) {
			id := arg(c)["id"].(string)
			return done(map[string]any{"id": id, "status": s.orders[id], "total": map[string]any{"amount": 0, "currency": "IRT"}})
		}),
	}
}

type world struct {
	shop   *shop
	bridge *Bridge
	srv    *httptest.Server // the bridge's public side
}

func newWorld(t *testing.T, items bool) *world {
	t.Helper()
	sh := &shop{carts: map[string][]map[string]any{}, addrs: map[string][]map[string]any{}, orders: map[string]string{}, items: items}
	bizID, _ := oacrypto.NewIdentity(true)
	kem, _ := oacrypto.NewKEMKey(true)
	agentID, _ := oacrypto.NewIdentity(true)
	mux := http.NewServeMux()
	store := httptest.NewServer(mux)
	t.Cleanup(store.Close)
	agentURL := store.URL + "/bridge-agent.json"
	agentDoc, err := oa.SignDocument(oa.Document{Name: "bridge", PQ: "required", Keys: oa.Keys{Sign: []oa.Key{{KID: "b1", Alg: agentID.Public().Alg, Pub: agentID.Public().Encode()}}}}, agentID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc("/bridge-agent.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(agentDoc) })
	srv := &oa.Server{
		Doc: oa.Document{Name: "Ketab shop", Endpoint: store.URL + "/oa"}, Host: store.Listener.Addr().String(), Identity: bizID,
		KEMs: map[string]*oacrypto.KEMKey{"k": kem}, SignKID: "s",
		Agents:   oa.StaticAgents{agentURL: {Sign: agentID.Public(), PQ: "required", Hybrid: true}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Tools: sh.tools(),
	}
	mux.Handle("/oa", srv)
	mux.HandleFunc(oa.WellKnown, srv.ServeDiscovery)
	w := &world{shop: sh}
	pub := http.NewServeMux()
	w.srv = httptest.NewServer(pub)
	t.Cleanup(w.srv.Close)
	w.bridge = &Bridge{Client: &oa.Client{Identity: agentID, AgentURL: agentURL, PQ: "required", Pins: &oa.MemoryPins{}, HTTP: store.Client()},
		Store: store.URL + oa.WellKnown, Base: w.srv.URL + "/b/shop", ACPToken: "acp-test-token", PollEvery: -1}
	pub.Handle("/b/shop/", http.StripPrefix("/b/shop", w.bridge.Handler()))
	return w
}

func do(t *testing.T, method, u string, body any, hdr map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	q, _ := http.NewRequest(method, u, rd)
	q.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		q.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

var ucpH = map[string]string{"UCP-Agent": `profile="https://agent.example/.well-known/ucp"`, "Request-Id": "r1"}

// A UCP agent finds the store, searches, and reaches «ready» in one call; the buyer finishes on the continue page
// with the store's own code and lands on the store's pay link; when the store says paid, the checkout is completed.
func TestUCPJourney(t *testing.T) {
	for _, items := range []bool{true, false} {
		w := newWorld(t, items)
		base := w.bridge.Base
		st, prof, _ := do(t, "GET", base+"/.well-known/ucp", nil, nil)
		if st != 200 || prof["ucp"].(map[string]any)["services"].(map[string]any)["dev.ucp.shopping"].([]any)[0].(map[string]any)["endpoint"] != base+"/ucp/v1" || prof["name"] != "Ketab shop" {
			t.Fatalf("profile: %d %v", st, prof)
		}
		st, res, _ := do(t, "POST", base+"/ucp/v1/catalog/search", map[string]any{"query": "book"}, ucpH)
		if st != 200 || len(res["products"].([]any)) != 2 {
			t.Fatalf("search: %d %v", st, res)
		}
		st, res, _ = do(t, "POST", base+"/ucp/v1/catalog/lookup", map[string]any{"ids": []string{"b2", "nope"}}, ucpH)
		p := res["products"].([]any)
		if st != 200 || len(p) != 1 || p[0].(map[string]any)["price_range"].(map[string]any)["min"].(map[string]any)["amount"] != float64(70000) {
			t.Fatalf("lookup (sale price, unknown id left out): %d %v", st, res)
		}
		st, res, _ = do(t, "POST", base+"/ucp/v1/catalog/product", map[string]any{"id": "nope"}, ucpH)
		if st != 200 || res["ucp"].(map[string]any)["status"] != "error" || res["messages"].([]any)[0].(map[string]any)["code"] != "not_found" { // catalog/rest: an answer, not a 404
			t.Fatalf("unknown product: %d %v", st, res)
		}
		st, res, _ = do(t, "POST", base+"/ucp/v1/catalog/product", map[string]any{"id": "b1"}, ucpH)
		one := res["product"].(map[string]any)
		v0 := one["variants"].([]any)[0].(map[string]any)
		if st != 200 || one["description"].(map[string]any)["plain"] == "" || v0["availability"].(map[string]any)["available"] != true || v0["description"].(map[string]any)["plain"] == "" {
			t.Fatalf("a product as UCP's schema has it: %v", one)
		}
		h := map[string]string{"Idempotency-Key": "k-1"}
		for k, v := range ucpH {
			h[k] = v
		}
		body := map[string]any{"line_items": []any{map[string]any{"item": map[string]any{"id": "b1"}, "quantity": 1}, map[string]any{"item": map[string]any{"id": "b2"}, "quantity": 2}},
			"buyer":       map[string]any{"email": "buyer@example.com", "first_name": "Sam"},
			"fulfillment": map[string]any{"methods": []any{map[string]any{"type": "shipping", "destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran", "postal_code": "1234567890"}}}}}}
		st, co, _ := do(t, "POST", base+"/ucp/v1/checkout-sessions", body, h)
		if st != 201 || co["status"] != "requires_escalation" || co["continue_url"] == nil || co["totals"].([]any)[1].(map[string]any)["amount"] != float64(260000) {
			t.Fatalf("create: %d %v", st, co)
		}
		id := co["id"].(string)
		// the same Idempotency-Key and body: the same checkout; another body: 409
		st2, co2, _ := do(t, "POST", base+"/ucp/v1/checkout-sessions", body, h)
		if st2 != 201 || co2["id"] != id {
			t.Fatalf("replay: %d %v", st2, co2["id"])
		}
		if st, _, _ := do(t, "POST", base+"/ucp/v1/checkout-sessions", map[string]any{"line_items": []any{}}, h); st != 409 {
			t.Fatalf("key reused with another body: %d", st)
		}
		st, co, _ = do(t, "POST", base+"/ucp/v1/checkout-sessions/"+id+"/complete", map[string]any{}, ucpH)
		if st != 200 || co["status"] != "requires_escalation" || !strings.HasSuffix(co["continue_url"].(string), "/continue/"+id) {
			t.Fatalf("complete: %d %v", st, co)
		}
		pay := finishOnPage(t, w, co["continue_url"].(string), "buyer@example.com")
		if pay != "https://shop.example/pay/o1" {
			t.Fatalf("pay link: %q", pay)
		}
		_, co, _ = do(t, "GET", base+"/ucp/v1/checkout-sessions/"+id, nil, ucpH)
		if co["status"] != "complete_in_progress" || co["order"].(map[string]any)["id"] != "o1" {
			t.Fatalf("after the page: %v", co)
		}
		w.shop.mu.Lock()
		w.shop.orders["o1"] = "processing"
		w.shop.mu.Unlock()
		_, co, _ = do(t, "GET", base+"/ucp/v1/checkout-sessions/"+id, nil, ucpH)
		if co["status"] != "completed" {
			t.Fatalf("after paying: %v", co["status"])
		}
	}
}

var formRe = regexp.MustCompile(`name="form" value="([0-9a-f]+)"`)

// finishOnPage plays the buyer on the continue page in Persian: a wrong code first, then the right one; it gives
// where the page sent the browser.
func finishOnPage(t *testing.T, w *world, page, contact string) string {
	return finishOnPageCode(t, w, page, contact, "1234")
}

func finishOnPageCode(t *testing.T, w *world, page, contact, code string) string {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func() string {
		q, _ := http.NewRequest("GET", page, nil)
		q.Header.Set("Accept-Language", "fa-IR,fa;q=0.9")
		resp, err := hc.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.Header.Get("X-Frame-Options") != "DENY" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("page headers: %v", resp.Header)
		}
		return string(b)
	}
	post := func(form url.Values) (*http.Response, string) {
		q, _ := http.NewRequest("POST", page, strings.NewReader(form.Encode()))
		q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		q.Header.Set("Accept-Language", "fa")
		resp, err := hc.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	html := get()
	if !strings.Contains(html, `dir="rtl"`) || !strings.Contains(html, "تکمیل خرید از") || !strings.Contains(html, " تومان") {
		t.Fatalf("first page:\n%s", html)
	}
	tok := formRe.FindStringSubmatch(html)[1]
	if r, _ := post(url.Values{"form": {"stale"}, "do": {"send"}, "contact": {contact}}); r.StatusCode != 403 {
		t.Fatalf("a stale form token: %d", r.StatusCode)
	}
	_, html = post(url.Values{"form": {tok}, "do": {"send"}, "contact": {contact}})
	if !strings.Contains(html, "رقمی که فروشگاه به "+contact+" فرستاد") {
		t.Fatalf("code step:\n%s", html)
	}
	_, html = post(url.Values{"form": {tok}, "do": {"verify"}, "code": {"0000"}})
	if !strings.Contains(html, "کد درست نبود") {
		t.Fatalf("wrong code:\n%s", html)
	}
	r, _ := post(url.Values{"form": {tok}, "do": {"verify"}, "code": {code}})
	if r.StatusCode != http.StatusSeeOther {
		t.Fatalf("right code: %d", r.StatusCode)
	}
	if html := get(); !strings.Contains(html, "رفتن به صفحه‌ی پرداخت") {
		t.Fatalf("page after: %s", html)
	}
	return r.Header.Get("Location")
}

// ACP: off without its token, its headers required, one call to ready with the buyer and the address.
func TestACP(t *testing.T) {
	w := newWorld(t, true)
	base := w.bridge.Base
	body := map[string]any{"currency": "irt", "capabilities": map[string]any{}, "line_items": []any{map[string]any{"id": "b1", "quantity": 1}},
		"buyer":               map[string]any{"email": "buyer@example.com", "first_name": "Sam"},
		"fulfillment_details": map[string]any{"address": map[string]any{"name": "Sam", "line_one": "1 Main St", "city": "Tehran", "state": "", "country": "IR", "postal_code": "1234567890"}}}
	if st, _, _ := do(t, "POST", base+"/checkout_sessions", body, map[string]string{"API-Version": ACPVersion, "Idempotency-Key": "a1"}); st != 401 {
		t.Fatalf("no bearer: %d", st)
	}
	auth := map[string]string{"Authorization": "Bearer acp-test-token", "Idempotency-Key": "a1"}
	if st, _, _ := do(t, "POST", base+"/checkout_sessions", body, auth); st != 400 {
		t.Fatalf("no API-Version: %d", st)
	}
	auth["API-Version"] = ACPVersion
	st, s, _ := do(t, "POST", base+"/checkout_sessions", body, auth)
	if st != 201 || s["status"] != "requires_escalation" || s["continue_url"] == nil || s["currency"] != "irt" || s["capabilities"] == nil {
		t.Fatalf("create: %d %v", st, s)
	}
	id := s["id"].(string)
	auth["Idempotency-Key"] = "a2"
	st, s, _ = do(t, "POST", base+"/checkout_sessions/"+id+"/complete", map[string]any{}, auth)
	if st != 200 || s["status"] != "requires_escalation" {
		t.Fatalf("complete: %d %v", st, s)
	}
	auth["Idempotency-Key"] = "a3"
	st, s, _ = do(t, "POST", base+"/checkout_sessions/"+id+"/cancel", map[string]any{}, auth)
	if st != 200 || s["status"] != "canceled" {
		t.Fatalf("cancel: %d %v", st, s)
	}
	w.bridge.ACPToken = ""
	if st, _, _ := do(t, "GET", base+"/checkout_sessions/"+id, nil, nil); st != 404 {
		t.Fatalf("ACP off without a token: %d", st)
	}
}

// A plain MCP agent, with the official Go SDK: five tools, a checkout in one call, continueUrl to hand the buyer.
func TestMCP(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: w.bridge.Base + "/mcp", DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tl, err := cs.ListTools(ctx, nil)
	if err != nil || len(tl.Tools) != 5 {
		t.Fatalf("tools: %v %v", err, tl)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "create_checkout", Arguments: map[string]any{"items": []any{map[string]any{"productId": "b2", "quantity": 3}},
		"phone": "09120000000", "name": "Sam", "address": "1 Main St", "city": "Tehran"}})
	if err != nil || res.IsError {
		t.Fatalf("create: %v %+v", err, res)
	}
	out := res.StructuredContent.(map[string]any)
	if out["status"] != "requires_escalation" || fmt.Sprint(out["total"]) != "210000" || !strings.Contains(out["continueUrl"].(string), "/continue/") {
		t.Fatalf("checkout: %v", out)
	}
	res, _ = cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_product", Arguments: map[string]any{"id": "nope"}})
	if !res.IsError {
		t.Fatalf("unknown product is not an error: %+v", res)
	}
}

// A checkout asks the store for at most 3 codes: the bridge is not a way to flood a phone with messages.
func TestCodeLimit(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	c, err := w.bridge.Create(ctx, Input{Items: []Want{{"b1", 1}}, Address: &Address{Line: "1 Main St", City: "Tehran"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxCodes; i++ {
		if _, err := w.bridge.SendCode(ctx, c, "09120000000"); err != nil {
			t.Fatalf("code %d: %v", i+1, err)
		}
	}
	if _, err := w.bridge.SendCode(ctx, c, "09120000000"); err == nil {
		t.Fatal("a fourth code went out")
	}
	if w.shop.codes != MaxCodes {
		t.Fatalf("the store sent %d codes", w.shop.codes)
	}
	if _, err := w.bridge.SendCode(ctx, &Checkout{ID: newID()}, "not a contact"); err == nil {
		t.Fatal("a bad contact went to the store")
	}
	// many checkouts, one phone: at most MaxCodesPerContact in an hour reach the store
	for i := 0; i < 3; i++ {
		c2, _ := w.bridge.Create(ctx, Input{Items: []Want{{"b1", 1}}})
		_, _ = w.bridge.SendCode(ctx, c2, "09120000000")
		_, _ = w.bridge.SendCode(ctx, c2, "+98 912 000 0000")
	}
	if w.shop.codes != MaxCodesPerContact {
		t.Fatalf("one phone got %d codes across checkouts, want %d", w.shop.codes, MaxCodesPerContact)
	}
}
