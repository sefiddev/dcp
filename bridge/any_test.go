package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// Any language in, every language out: a store of each language is read by its reader, served again by the bridge, and
// asked in every language through another reader. What goes in comes out the same: the product, its price, the sums, and
// the page where the buyer pays.

const feedJSONDoc = `{"products":[
 {"id":"b1","title":"Book one","link":"https://shop.example/b1","price":"120000 IRT","availability":"in_stock"},
 {"id":"b2","title":"Book two","link":"https://shop.example/b2","price":"80000 IRT","sale_price":"70000 IRT","availability":"in_stock"}]}`

// again serves a store read by src, as the host does: every face, and DCP under its own keys.
func again(t *testing.T, src Source, store string) (*Bridge, string) {
	t.Helper()
	id, err := oacrypto.NewIdentity(true)
	if err != nil {
		t.Fatal(err)
	}
	kem, err := oacrypto.NewKEMKey(true)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	b := &Bridge{Source: src, Store: store, Base: srv.URL + "/any/shop", ACPToken: "second", PollEvery: -1,
		Business: &oa.Server{Identity: id, SignKID: "s", KEMs: map[string]*oacrypto.KEMKey{"k": kem}, Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Agents: anyAgent{agentPub: agentKeys(t).Public()}}}
	mux.Handle("/any/shop/", http.StripPrefix("/any/shop", b.Handler()))
	mux.HandleFunc("/feed.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(feedJSONDoc)) })
	return b, srv.URL
}

var theAgent *oacrypto.Identity

func agentKeys(t *testing.T) *oacrypto.Identity {
	t.Helper()
	if theAgent == nil {
		id, err := oacrypto.NewIdentity(true)
		if err != nil {
			t.Fatal(err)
		}
		theAgent = id
	}
	return theAgent
}

type anyAgent struct{ agentPub oacrypto.PublicIdentity }

func (a anyAgent) Agent(context.Context, string) (oa.AgentInfo, error) {
	return oa.AgentInfo{Sign: a.agentPub, PQ: "preferred", Hybrid: true}, nil
}

// readers are the four ways to read a store that the bridge itself serves at base.
func readers(base, token, feed string) map[string]Source {
	return map[string]Source{
		"ucp":     &UCP{Profile: base + "/.well-known/ucp", Agent: "https://agent.example/ucp.json"},
		"ucp-mcp": UCPAt(base+"/ucp/mcp", "https://agent.example/ucp.json", nil),
		"acp":     &ACP{Base: base, Token: token, Feed: &Feed{At: feed}},
		"mcp":     &MCP{At: base + "/mcp"},
	}
}

func TestEveryLanguageInEveryLanguageOut(t *testing.T) {
	w := newWorld(t, true)
	first := w.bridge.Base
	ctx := t.Context()
	cells := 0
	_, feedAt := again(t, &MCP{}, first)
	for in, src := range readers(first, "acp-test-token", feedAt+"/feed.json") {
		b, origin := again(t, src, first)
		outs := readers(b.Base, "second", origin+"/feed.json")
		for out, face := range outs {
			t.Run(in+" in, "+out+" out", func(t *testing.T) {
				ps, err := face.Search(ctx, "book", 10)
				if err != nil || len(ps) != 2 {
					t.Fatalf("search: %v %+v", err, ps)
				}
				p, err := face.Product(ctx, ps[1].ID)
				if err != nil || p.Title != "Book two" || p.Effective() != (Money{Amount: 70000, Currency: "IRT"}) || !p.InStock {
					t.Fatalf("product: %v %+v", err, p)
				}
				o, err := face.Open(ctx, Input{Items: []Want{{ps[0].ID, 1}, {ps[1].ID, 2}}, Buyer: &Buyer{Email: "a@example.com", Name: "Ada Byron"}, Address: &Address{Line: "1 Main St", City: "Helsinki", Postcode: "00100", Country: "FI"}})
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				if o.Total != 260000 || o.Currency != "IRT" || len(o.Lines) != 2 || o.Lines[1].Quantity != 2 || o.Lines[1].Total != 140000 || o.Lines[1].Title != "Book two" {
					t.Fatalf("checkout: %+v", o)
				}
				if o.Status != "requires_escalation" || !strings.Contains(o.Continue, "/b/shop/continue/") {
					t.Fatalf("the buyer is not sent to the store's own page: %s %q", o.Status, o.Continue)
				}
				cells++
			})
		}
		t.Run(in+" in, dcp out", func(t *testing.T) { askDCP(t, b); cells++ })
		t.Run(in+" in, a2a out", func(t *testing.T) { askA2A(t, b); cells++ })
	}
	if cells != 24 {
		t.Errorf("%d of 24 ways stand", cells)
	}
}

// askDCP is a DCP agent at a store that knows nothing of DCP.
func askDCP(t *testing.T, b *Bridge) {
	t.Helper()
	ctx := t.Context()
	c := &oa.Client{Identity: agentKeys(t), AgentURL: "https://agent.example/.well-known/open-action.json", Pins: &oa.MemoryPins{}}
	site, err := c.Discover(ctx, b.Base+oa.WellKnown)
	if err != nil {
		t.Fatal(err)
	}
	guest := oa.CallOptions{Guest: strings.Repeat("g", 32)}
	call := func(tool string, args any) (*oa.Envelope, map[string]any) {
		t.Helper()
		opts := guest
		if tool == "checkout.start" { // an order's own two rules hold here too (spec §5, §13.2): the person's yes, a once-only key
			opts.IdempotencyKey = newID()
		}
		r, err := c.Call(ctx, site, tool, args, opts)
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		m := map[string]any{}
		_ = json.Unmarshal(r.StructuredContent.Data, &m)
		if strings.HasPrefix(tool, "cart.") && m["lines"] == nil {
			t.Fatalf("%s: %+v", tool, r.StructuredContent.Reason)
		}
		return r.StructuredContent, m
	}
	_, found := call("products.search", map[string]any{"q": "book"})
	list := found["products"].([]any)
	if len(list) != 2 {
		t.Fatalf("%v", found)
	}
	one := list[0].(map[string]any)["id"].(string)
	if _, p := call("products.get", map[string]any{"id": one}); p["title"] != "Book one" {
		t.Fatalf("%v", p)
	}
	call("cart.add", map[string]any{"productId": one})
	_, cart := call("cart.add", map[string]any{"productId": one, "quantity": 2})
	lines := cart["lines"].([]any)
	if len(lines) != 1 || lines[0].(map[string]any)["quantity"].(float64) != 3 || cart["total"].(map[string]any)["amount"].(float64) != 360000 {
		t.Fatalf("adding what is there adds to its line: %v", cart)
	}
	if _, cart = call("cart.remove", map[string]any{"lineId": lines[0].(map[string]any)["lineId"], "quantity": 1}); cart["total"].(map[string]any)["amount"].(float64) != 240000 {
		t.Fatalf("%v", cart)
	}
	call("checkout.handoff", map[string]any{"email": "a@example.com", "address": map[string]any{"line": "1 Main St", "city": "Helsinki", "postcode": "00100", "country": "FI"}})
	e, _ := call("checkout.start", map[string]any{})
	if e.Status != oa.StatusNeeds || e.Reason == nil || !strings.Contains(e.Reason.Continue, "/b/shop/continue/") {
		t.Fatalf("no door at the end: %+v", e.Reason)
	}
	if e, _ = call("products.get", map[string]any{"id": "nothing"}); e.Status != oa.StatusRefused || e.Reason.Code != oa.ReasonInvalid {
		t.Fatalf("%+v", e)
	}
	if _, cart = call("cart.clear", map[string]any{}); len(cart["lines"].([]any)) != 0 {
		t.Fatalf("%v", cart)
	}
}

func askA2A(t *testing.T, b *Bridge) {
	t.Helper()
	say := func(data map[string]any, c string) (map[string]any, string) {
		t.Helper()
		msg := map[string]any{"kind": "message", "role": "user", "messageId": newID(), "parts": []any{map[string]any{"kind": "data", "data": data}}}
		if c != "" {
			msg["contextId"] = c
		}
		code, out, _ := do(t, "POST", b.Base+"/a2a", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "message/send", "params": map[string]any{"message": msg}}, nil)
		if code != 200 || out["error"] != nil {
			t.Fatalf("%d %v", code, out)
		}
		r := out["result"].(map[string]any)
		return r, r["contextId"].(string)
	}
	ps, err := b.Search(t.Context(), "book", 5)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := say(map[string]any{"action": "add_to_checkout", "product_id": ps[0].ID, "quantity": 1}, "")
	if s := fmt.Sprint(r); !strings.Contains(s, "120000") || !strings.Contains(s, "continue_url") {
		t.Fatalf("%s", s)
	}
}

// Real stores, as they answered on 2026-12-27 (testdata/real-*.json, cut to a few products).
func TestRealShopifyAnswers(t *testing.T) {
	for file, want := range map[string]Product{
		"real-allbirds-search.json": {ID: "7199639601232", Title: "Men's Wool Runner NZ - Dark Grey (Light Grey Sole)", URL: "https://www.allbirds.com/products/mens-wool-runner-nz", Price: Money{Amount: 11000, Currency: "USD"}, InStock: true},
		"real-kith-search.json":     {ID: "8285871112320", Title: "Kith Williams III Hoodie - Black", URL: "https://kith.com/products/khm034166-001", Price: Money{Amount: 16500, Currency: "USD"}, InStock: true},
	} {
		body, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				Params struct {
					Name      string `json:"name"`
					Arguments struct {
						Meta struct {
							Agent struct {
								Profile string `json:"profile"`
							} `json:"ucp-agent"`
						} `json:"meta"`
					} `json:"arguments"`
				} `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&q)
			asked = append(asked, q.Params.Name+" as "+q.Params.Arguments.Meta.Agent.Profile)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		u := UCPAt(srv.URL, "https://agent.example/ucp.json", nil)
		u.fixed.shopify = true
		ps, err := u.Search(t.Context(), "wool", 10)
		if err != nil || len(ps) == 0 {
			t.Fatalf("%s: %v", file, err)
		}
		p := ps[0]
		if p.ID != want.ID || p.Title != want.Title || p.URL != want.URL || p.Price != want.Price || p.InStock != want.InStock || !strings.HasPrefix(p.Image, "https://cdn.shopify.com/") {
			t.Errorf("%s: %+v", file, p)
		}
		if len(p.Variants) < 2 || p.Variants[0].Attributes["Size"] == "" || strings.Contains(p.Variants[0].ID, "gid") {
			t.Errorf("%s: %+v", file, p.Variants)
		}
		if asked[0] != "search_catalog as https://agent.example/ucp.json" {
			t.Errorf("%v", asked)
		}
	}
}

func TestAStoreThatAsksForOurProfile(t *testing.T) {
	_, err := toolAnswer([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"UCP discovery failed","data":{"code":"invalid_profile_url","content":"Unable to fetch agent profile: Missing profile uri","continue_url":"https://kithnyc.myshopify.com/"}}}`))
	var se *StoreError
	if !errors.As(err, &se) || se.Code != "invalid_profile_url" || se.Field != "https://kithnyc.myshopify.com/" {
		t.Errorf("%v", err)
	}
}

func TestPrices(t *testing.T) {
	for s, want := range map[string]Money{"79.99 USD": {Amount: 7999, Currency: "USD"}, "EUR 79.99": {Amount: 7999, Currency: "EUR"}, "€1.299,00": {Amount: 129900, Currency: "EUR"}, "1,299.00 GBP": {Amount: 129900, Currency: "GBP"}, "£5": {Amount: 500, Currency: "GBP"}, "1299 JPY": {Amount: 1299, Currency: "JPY"}, "1.250 KWD": {Amount: 1250, Currency: "KWD"}, "1.299 EUR": {Amount: 129900, Currency: "EUR"}, "12,5 EUR": {Amount: 1250, Currency: "EUR"}} {
		if got, ok := parsePrice(s, ""); !ok || got != want {
			t.Errorf("%s: %+v", s, got)
		}
	}
	for _, s := range []string{"", "EUR", "free", "12"} {
		if got, ok := parsePrice(s, ""); ok {
			t.Errorf("%q is no price: %+v", s, got)
		}
	}
}

func TestFeeds(t *testing.T) {
	csvDoc := "id,title,link,image_link,price,sale_price,availability,item_group_id,color,size\n" +
		"s-42,Blue sneakers,https://s.example/p/1,https://s.example/1.webp,129.00 EUR,99.00 EUR,in stock,s,Blue,42\n" +
		"s-43,Blue sneakers,https://s.example/p/1,https://s.example/1.webp,129.00 EUR,99.00 EUR,out of stock,s,Blue,43\n" +
		"h,\"Wool hat, grey\",https://s.example/p/2,,19.95 EUR,,in stock,,Grey,\n"
	xmlDoc := `<?xml version="1.0"?><rss xmlns:g="http://base.google.com/ns/1.0"><channel><title>Shop</title>
<item><g:id>s-42</g:id><title>Blue sneakers</title><link>https://s.example/p/1</link><g:image_link>https://s.example/1.webp</g:image_link><g:price>129.00 EUR</g:price><g:sale_price>99.00 EUR</g:sale_price><g:availability>in_stock</g:availability><g:item_group_id>s</g:item_group_id><g:color>Blue</g:color><g:size>42</g:size></item>
<item><g:id>s-43</g:id><title>Blue sneakers</title><link>https://s.example/p/1</link><g:image_link>https://s.example/1.webp</g:image_link><g:price>129.00 EUR</g:price><g:sale_price>99.00 EUR</g:sale_price><g:availability>out_of_stock</g:availability><g:item_group_id>s</g:item_group_id><g:color>Blue</g:color><g:size>43</g:size></item>
<item><g:id>h</g:id><title>Wool hat, grey</title><link>https://s.example/p/2</link><g:price>19.95 EUR</g:price><g:availability>in_stock</g:availability><g:color>Grey</g:color></item></channel></rss>`
	lines := `{"id":"s-42","title":"Blue sneakers","link":"https://s.example/p/1","image_link":"https://s.example/1.webp","price":{"amount":12900,"currency":"EUR"},"sale_price":{"amount":9900,"currency":"EUR"},"availability":"in_stock","item_group_id":"s","color":"Blue","size":"42"}
{"id":"s-43","title":"Blue sneakers","link":"https://s.example/p/1","image_link":"https://s.example/1.webp","price":{"amount":12900,"currency":"EUR"},"sale_price":{"amount":9900,"currency":"EUR"},"availability":"out_of_stock","item_group_id":"s","color":"Blue","size":"43"}
{"id":"h","title":"Wool hat, grey","link":"https://s.example/p/2","price":{"amount":1995,"currency":"EUR"},"availability":"in_stock","color":"Grey"}`
	for name, doc := range map[string]string{"csv": csvDoc, "tsv": strings.ReplaceAll(strings.ReplaceAll(csvDoc, `"Wool hat, grey"`, "Wool hat; grey"), ",", "\t"), "xml": xmlDoc, "jsonl": lines} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(doc)) }))
		defer srv.Close()
		f := &Feed{At: srv.URL}
		ps, err := f.Search(t.Context(), "sneaker blue 42", 5)
		if err != nil || len(ps) != 1 {
			t.Fatalf("%s: %v %+v", name, err, ps)
		}
		p := ps[0]
		if p.ID != "s" || len(p.Variants) != 2 || p.Price != (Money{Amount: 12900, Currency: "EUR"}) || p.Effective() != (Money{Amount: 9900, Currency: "EUR"}) || !p.InStock || p.Variants[0].Attributes["Size"] != "42" || p.Variants[1].InStock || p.Image != "https://s.example/1.webp" {
			t.Errorf("%s: %+v", name, p)
		}
		h, err := f.Product(t.Context(), "h")
		if err != nil || h.Price != (Money{Amount: 1995, Currency: "EUR"}) || len(h.Variants) != 0 {
			t.Errorf("%s: %v %+v", name, err, h)
		}
		if v, err := f.Product(t.Context(), "s:s-43"); err != nil || v.ID != "s" {
			t.Errorf("%s: a variant finds its product: %v %+v", name, err, v)
		}
	}
}

// A real shop answers for one product with one of its sizes. The rest is asked for, and a size is bought by its own id.
func TestEverySizeOfOneProduct(t *testing.T) {
	sizes := []string{"8", "9", "10", "11"}
	var bought string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Params struct {
				Name      string `json:"name"`
				Arguments struct {
					Catalog struct {
						Selected []struct{ Name, Label string } `json:"selected"`
					} `json:"catalog"`
					Cart struct {
						Lines []struct {
							Item struct {
								ID string `json:"id"`
							} `json:"item"`
							Quantity int `json:"quantity"`
						} `json:"line_items"`
					} `json:"cart"`
				} `json:"arguments"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		var out map[string]any
		switch q.Params.Name {
		case "get_product":
			size, vals := "8", []any{}
			for _, s := range q.Params.Arguments.Catalog.Selected {
				size = s.Label
			}
			for _, s := range sizes {
				v := map[string]any{"label": s}
				if len(q.Params.Arguments.Catalog.Selected) > 0 {
					v["available"], v["exists"] = s != "11", true
				}
				vals = append(vals, v)
			}
			price := map[string]any{"amount": 11000, "currency": "USD"}
			out = map[string]any{"product": map[string]any{"id": "gid://shopify/Product/7", "title": "Wool Runner", "url": "https://s.example/p", "price_range": map[string]any{"min": price, "max": price}, "options": []any{map[string]any{"name": "Size", "values": vals}},
				"variants": []any{map[string]any{"id": "gid://shopify/ProductVariant/1" + size, "title": size, "price": price, "availability": map[string]any{"available": true}, "options": []any{map[string]any{"name": "Size", "label": size}}}}}}
		case "create_cart":
			l := q.Params.Arguments.Cart.Lines[0]
			bought = l.Item.ID
			out = map[string]any{"cart": map[string]any{"id": "gid://shopify/Cart/1", "currency": "USD", "continue_url": "https://s.example/cart/1", "line_items": []any{map[string]any{"id": "l1", "quantity": l.Quantity, "item": map[string]any{"id": l.Item.ID, "title": "Wool Runner", "price": 11000}}},
				"totals": []any{map[string]any{"type": "subtotal", "amount": 22000}, map[string]any{"type": "total", "amount": 22000}}}}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": out, "content": []any{}}})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	u := UCPAt(srv.URL, "https://agent.example/ucp.json", nil)
	u.fixed.shopify = true
	p, err := u.Product(t.Context(), "7")
	if err != nil || len(p.Variants) != 4 {
		t.Fatalf("%v %+v", err, p)
	}
	for i, v := range p.Variants {
		if v.Attributes["Size"] != sizes[i] || v.InStock != (sizes[i] != "11") || v.Price != (Money{Amount: 11000, Currency: "USD"}) {
			t.Errorf("%d: %+v", i, v)
		}
	}
	var se *StoreError
	if _, err = u.Open(t.Context(), Input{Items: []Want{{"7", 1}}}); !errors.As(err, &se) || se.Code != "choice" || bought != "" {
		t.Fatalf("a size is never guessed: %v, bought %q", err, bought)
	}
	o, err := u.Open(t.Context(), Input{Items: []Want{{"7:" + p.Variants[2].ID, 2}}})
	if err != nil || bought != "gid://shopify/ProductVariant/110" || o.Total != 22000 || o.Continue != "https://s.example/cart/1" || o.Lines[0].ProductID != "7:"+p.Variants[2].ID || o.Status != "requires_escalation" {
		t.Fatalf("size 10 was asked for: %v, bought %q, %+v", err, bought, o)
	}
}

// A store that takes orders and keeps its catalogue to itself: nothing of a catalogue is promised in its name, and an
// agent that searches anyway hears why.
func TestAStoreThatKeepsItsCatalogue(t *testing.T) {
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/ucp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ucp":{"version":"2026-04-08","services":{"dev.ucp.shopping":[{"transport":"rest","endpoint":"http://` + r.Host + `/ucp"}]},"capabilities":{"dev.ucp.shopping.checkout":[{"version":"2026-04-08"}]}}}`))
	}))
	defer silent.Close()
	for name, src := range map[string]Source{"ucp": &UCP{Profile: silent.URL + "/.well-known/ucp", Agent: "https://us.example/{version}.json", HTTP: silent.Client()}, "acp": &ACP{Base: silent.URL + "/acp", Token: "t"}} {
		b := &Bridge{Store: silent.URL, Base: "https://us.example/b/shop", Name: "Shop", Source: src}
		h := b.Handler()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/ucp", nil))
		if p := rec.Body.String(); strings.Contains(p, "catalog") || !strings.Contains(p, "dev.ucp.shopping.checkout") {
			t.Errorf("%s: %s", name, p)
		}
		if _, err := b.Search(t.Context(), "hat", 5); !errors.Is(err, ErrNoCatalog) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A shop of Sefid's own profile writes its prices plainly, 29.95, and says the currency beside them. The first one that
// sold in euros told agents 30 of nothing (2026-12-27). Iran's toman has no smaller unit and stays as it was written.
func TestPlainPrices(t *testing.T) {
	read := func(doc string) *Product {
		var o struct {
			Products []Product `json:"products"`
			Currency string    `json:"currency"`
		}
		if err := json.Unmarshal([]byte(doc), &o); err != nil {
			t.Fatal(err)
		}
		return &(&Bridge{}).priced(t.Context(), o.Products, o.Currency)[0]
	}
	p := read(`{"currency":"EUR","products":[{"id":"1","title":"Hat","price":29.95,"salePrice":19.9,"inStock":true,"variations":[{"id":"2","price":1299,"inStock":true}]}]}`)
	if p.Price != (Money{Amount: 2995, Currency: "EUR"}) || p.Effective() != (Money{Amount: 1990, Currency: "EUR"}) || p.Variants[0].Price != (Money{Amount: 129900, Currency: "EUR"}) {
		t.Errorf("euros: %+v", p)
	}
	if p = read(`{"currency":"IRT","products":[{"id":"1","title":"کتاب","price":291000,"inStock":true}]}`); p.Price != (Money{Amount: 291000, Currency: "IRT"}) {
		t.Errorf("toman: %+v", p.Price)
	}
	// money@1 is in the smallest unit already
	if p = read(`{"currency":"EUR","products":[{"id":"1","title":"Hat","price":{"amount":2995,"currency":"EUR"},"inStock":true}]}`); p.Price != (Money{Amount: 2995, Currency: "EUR"}) {
		t.Errorf("money@1: %+v", p.Price)
	}
	// what is sold by size is offered by size alone: an agent that took the trainers themselves brought its buyer to an empty cart
	sized := `{"currency":"EUR","products":[{"id":"1","title":"Trainers","price":89.95,"inStock":true,"needsVariant":%t,"variations":[{"id":"2","attributes":{"size":"43"},"price":89.95,"inStock":true}]}]}`
	for needs, want := range map[bool]int{true: 1, false: 2} {
		if got := ucpProduct(*read(fmt.Sprintf(sized, needs)))["variants"].([]any); len(got) != want {
			t.Errorf("needsVariant %t: %d variants, want %d", needs, len(got), want)
		}
	}
	for cur, want := range map[string]int{"EUR": 2, "sek": 2, "JPY": 0, "KWD": 3, "IRR": 0, "IRT": 0, "": 0, "تومان": 0, "TOMAN": 0} {
		if got := Decimals(cur); got != want {
			t.Errorf("Decimals(%q) = %d, want %d", cur, got, want)
		}
	}
}

// A guest's cart at a DCP shop that has a checkout page of its own for it: the agent is ready at once and hands over the
// shop's page; a page of another house is nobody's to give.
func TestTheShopsOwnCheckout(t *testing.T) {
	b := &Bridge{Store: "https://shop.example/?rest_route=/sefid/v1/open-action/discovery", Base: "https://us.example/b/shop.example"}
	cart := func(page string) json.RawMessage {
		return json.RawMessage(`{"lines":[{"lineId":"a","productId":"7","name":"Hat","quantity":2,"price":29.95,"total":59.9}],"total":59.9,"currency":"EUR","totals":[{"type":"subtotal","amount":5990},{"type":"total","amount":5990}],"continue":"` + page + `"}`)
	}
	c := &Checkout{ID: newID()}
	if err := b.takeCart(c, cart("https://shop.example/checkout/?sefid-cart=0f")); err != nil {
		t.Fatal(err)
	}
	if c.Total != 5990 || c.Currency != "EUR" || c.Lines[0].Unit != 2995 || c.Lines[0].Total != 5990 || b.whereToFinish(c) != "https://shop.example/checkout/?sefid-cart=0f" {
		t.Fatalf("%+v", c)
	}
	if got := mappedTotals(c, false); len(got) != 2 {
		t.Fatalf("the typed totals and the cart no longer agree: %v", got)
	}
	for _, page := range []string{"https://evil.example/checkout/", "http://shop.example/checkout/", "https://shop.example.evil.example/", "https://user:pw@shop.example/"} {
		if err := b.takeCart(c, cart(page)); err != nil || c.Continue != "" || b.whereToFinish(c) != b.ContinueURL(c.ID) {
			t.Errorf("%s was taken: %q", page, c.Continue)
		}
	}
	if !sameHouse("www.shop.example", "shop.example") || !sameHouse("pay.shop.example", "shop.example") || sameHouse("shop.example", "") || sameHouse("notshop.example", "shop.example") {
		t.Error("whose house is it")
	}
}
