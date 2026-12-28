// Package sandbox is a small shop, a small agent and a receiver that knows nothing of DCP, all on this machine, for
// «dcp sandbox»: a purchase, and then the shop speaking first. Nothing here is for production: everything is in memory
// and the shop's sign-in code is handed to the agent in place of a phone.
package sandbox

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sefiddev/dcp/go/news"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// World is the three of them, running.
type World struct {
	ShopURL, AgentURL, HookURL string // the shop's document, the agent's document, the plain receiver
	Agent                      *oacrypto.Identity

	shop  *shop
	agent *oa.Client
	say   func(string, ...any)
	heard chan news.Envelope // what the agent was told
	plain chan string        // what the plain receiver was told
	stop  []func()
}

type product struct {
	ID, Title string
	Price     int64
	Stock     int
}

type shop struct {
	mu       sync.Mutex
	products []*product
	cart     map[string]map[string]int // by person: product id to quantity
	code     map[string]string
	orders   int
	id       *oacrypto.Identity
	srv      *oa.Server
	client   *oa.Client // the shop as a caller, with the same key
	log      *news.Log
	base     string
	waiting  []string // agents that asked to be told
	hook     string
	secret   string
}

const currency = "EUR"

var quiet = slog.New(slog.DiscardHandler) // the story is what a person reads here

func money(n int64) map[string]any { return map[string]any{"amount": n, "currency": currency} }

func (p *product) view(base string) map[string]any {
	return map[string]any{"id": p.ID, "title": p.Title, "url": base + "/p/" + p.ID, "price": money(p.Price), "inStock": p.Stock > 0}
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func serve(h http.Handler) (string, func(), error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	s := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = s.Serve(l) }()
	return "http://" + l.Addr().String(), func() { _ = s.Close() }, nil
}

// late lets a server's address be known before its handler is.
type late struct{ h http.Handler }

func (l *late) ServeHTTP(w http.ResponseWriter, r *http.Request) { l.h.ServeHTTP(w, r) }

// Start brings the three up. say is told each step, one line at a time.
func Start(say func(string, ...any)) (*World, error) {
	w := &World{say: say, heard: make(chan news.Envelope, 16), plain: make(chan string, 16)}
	shopH, agentH := &late{http.NotFoundHandler()}, &late{http.NotFoundHandler()}
	var base [3]string
	for i, h := range []http.Handler{shopH, agentH, http.HandlerFunc(w.receive)} {
		u, stop, err := serve(h)
		if err != nil {
			w.Close()
			return nil, err
		}
		base[i], w.stop = u, append(w.stop, stop)
	}
	w.ShopURL, w.AgentURL, w.HookURL = base[0]+oa.WellKnown, base[1]+oa.WellKnown, base[2]+"/hook"
	shopID, err := oacrypto.NewIdentity(false)
	if err != nil {
		return nil, err
	}
	if w.Agent, err = oacrypto.NewIdentity(false); err != nil {
		return nil, err
	}

	// the agent: it calls shops, and has a small endpoint of its own to be told news at
	w.agent = &oa.Client{Identity: w.Agent, AgentURL: w.AgentURL, PQ: "preferred", Pins: &oa.MemoryPins{}}
	trusts := oa.FetchedAgents{Allowed: []string{w.ShopURL}, Client: w.agent}
	agentSrv := &oa.Server{
		Doc:  oa.Document{Name: "Sandbox agent", Endpoint: base[1] + "/dcp", Interventions: []string{"signin_code", "quote", "payment_page"}},
		Host: strings.TrimPrefix(base[1], "http://"), Identity: w.Agent, SignKID: "agent-1", Agents: trusts, Replay: &oacrypto.MemoryGuard{}, Version: "1", Log: quiet,
		Tools: []oa.Tool{{Def: oa.ToolDef{Name: news.ReceiveTool, InputSchema: schema(`{"type":"object","required":["news","id","type","about","time","from","audience","text","jws"]}`)},
			Meta: oa.ToolMeta{When: "A business tells this agent what changed.", Confirm: "none", Key: "required"},
			Handle: func(ctx context.Context, c *oa.Call) (*oa.CallResult, error) {
				from, err := trusts.Agent(ctx, c.Agent)
				if err != nil {
					return nil, err
				}
				e, err := news.Verify(c.Args, c.Agent, from.Sign.Ed25519()) // the caller is the business it says it is from
				if err != nil {
					return oa.Answer(oa.Refused(oa.ReasonInvalid, "This news is not yours to tell.")), nil
				}
				w.heard <- e
				return oa.Answer(oa.Done("", map[string]bool{"heard": true})), nil
			}}},
	}
	agentH.h = mount(agentSrv)

	s := &shop{id: shopID, base: base[0], cart: map[string]map[string]int{}, code: map[string]string{}, log: &news.Log{}, hook: w.HookURL, secret: news.NewSecret(),
		products: []*product{{"kettle", "The Blue Kettle", 3400, 5}, {"lamp", "The Paper Lamp", 5200, 0}}}
	s.client = &oa.Client{Identity: shopID, AgentURL: w.ShopURL, PQ: "preferred", Pins: &oa.MemoryPins{}}
	s.srv = &oa.Server{
		Doc: oa.Document{Name: "Sandbox shop", Endpoint: base[0] + "/dcp", Profiles: []string{oa.CommerceProfile}, Interventions: []string{"signin_code", "quote", "payment_page"},
			News: &oa.NewsOffer{Carriers: []string{news.CarrierDCP, news.CarrierMCPEvents, news.CarrierWebhook, news.CarrierFeed}, Feed: base[0] + "/news.json"}},
		Host: strings.TrimPrefix(base[0], "http://"), Identity: shopID, SignKID: "shop-1", Replay: &oacrypto.MemoryGuard{}, Version: "1", Log: quiet,
		Agents: oa.FetchedAgents{Allowed: []string{w.AgentURL}, Client: s.client}, Feed: &oa.MemoryFeed{}, Events: s.log, Tools: s.tools(),
	}
	mux := http.NewServeMux()
	mux.Handle("/", mount(s.srv))
	mux.HandleFunc("/news.json", func(rw http.ResponseWriter, _ *http.Request) {
		b, err := news.FeedFile("Sandbox shop", base[0], base[0]+"/news.json", s.log.All())
		if err != nil {
			http.Error(rw, "unavailable", http.StatusServiceUnavailable)
			return
		}
		rw.Header().Set("Content-Type", news.FeedType)
		_, _ = rw.Write(b)
	})
	shopH.h = mux
	w.shop = s
	return w, nil
}

func mount(s *oa.Server) http.Handler {
	m := http.NewServeMux()
	m.Handle("/dcp", s)
	m.HandleFunc(oa.WellKnown, s.ServeDiscovery)
	return m
}

// Close stops everything.
func (w *World) Close() {
	for _, f := range w.stop {
		f()
	}
}

// receive is the plain receiver: it knows Standard Webhooks (an HMAC over three things) and nothing of DCP, so it is
// written without a single call into this repository's packages.
func (w *World) receive(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(w.shop.secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s.%s.%s", r.Header.Get("webhook-id"), r.Header.Get("webhook-timestamp"), body)
	if !hmac.Equal([]byte("v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("webhook-signature"))) {
		http.Error(rw, "bad signature", http.StatusUnauthorized)
		return
	}
	var m struct {
		Type string `json:"type"`
		Data struct {
			Text string `json:"text"`
			URL  string `json:"url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &m)
	w.plain <- fmt.Sprintf("%s: %s %s", m.Type, m.Data.Text, m.Data.URL)
	rw.WriteHeader(http.StatusNoContent)
}

// ───────────────────────── the shop ─────────────────────────

func (s *shop) find(id string) *product {
	for _, p := range s.products {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func who(c *oa.Call) string {
	if c.Identity != nil {
		return "person:" + c.Identity.Sub
	}
	return "guest:" + c.Guest
}

func (s *shop) cartView(of string) map[string]any {
	lines, total := []map[string]any{}, int64(0)
	for _, p := range s.products {
		if q := s.cart[of][p.ID]; q > 0 {
			lines = append(lines, map[string]any{"lineId": p.ID, "productId": p.ID, "title": p.Title, "quantity": q, "price": money(p.Price), "total": money(p.Price * int64(q))})
			total += p.Price * int64(q)
		}
	}
	return map[string]any{"rev": len(lines), "lines": lines, "total": money(total)}
}

func (s *shop) terms(of string) map[string]any {
	const post = 500
	lines, sub := []map[string]any{}, int64(0)
	for _, p := range s.products {
		if q := s.cart[of][p.ID]; q > 0 {
			lines = append(lines, map[string]any{"productId": p.ID, "title": p.Title, "quantity": q, "price": p.Price, "total": p.Price * int64(q)})
			sub += p.Price * int64(q)
		}
	}
	return map[string]any{"id": "q-" + oa.NewKey()[:12], "currency": currency, "lines": lines, "totals": []map[string]any{{"type": "subtotal", "amount": sub}, {"type": "delivery", "amount": post, "label": "Post"}, {"type": "total", "amount": sub + post}}}
}

func (s *shop) tools() []oa.Tool {
	type args struct {
		Q, ID, ProductID, Product, Phone, Code string
		Quantity                               int
		Quote                                  json.RawMessage
	}
	// one call at a time: the shop is small
	tool := func(name string, m oa.ToolMeta, in string, f func(c *oa.Call, a args) *oa.Envelope) oa.Tool {
		return oa.Tool{Def: oa.ToolDef{Name: name, InputSchema: schema(in)}, Meta: m, Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
			var a args
			if json.Unmarshal(c.Args, &a) != nil {
				return oa.Answer(oa.Refused(oa.ReasonInvalid, "These arguments do not fit.")), nil
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			return oa.Answer(f(c, a)), nil
		}}
	}
	const obj = `{"type":"object"}`
	return []oa.Tool{
		tool("products.search", oa.ToolMeta{When: "Search the shop.", Public: true, Read: true, Out: "product-list@1"}, `{"type":"object","properties":{"q":{"type":"string"}}}`, func(_ *oa.Call, a args) *oa.Envelope {
			out := []map[string]any{}
			for _, p := range s.products {
				if strings.Contains(strings.ToLower(p.Title), strings.ToLower(a.Q)) {
					out = append(out, p.view(s.base))
				}
			}
			return oa.Done("product-list@1", map[string]any{"products": out})
		}),
		tool("products.get", oa.ToolMeta{When: "One product.", Public: true, Read: true, Out: "product@1"}, obj, func(_ *oa.Call, a args) *oa.Envelope {
			if p := s.find(a.ID); p != nil {
				return oa.Done("product@1", p.view(s.base))
			}
			return oa.Refused(oa.ReasonUnavailable, "There is no such product.")
		}),
		tool("cart.get", oa.ToolMeta{When: "The cart.", Read: true, Out: "cart@1", Scope: "cart"}, obj, func(c *oa.Call, _ args) *oa.Envelope { return oa.Done("cart@1", s.cartView(who(c))) }),
		tool("cart.add", oa.ToolMeta{When: "Put a product in the cart.", Confirm: "none", Out: "cart@1", Scope: "cart"}, `{"type":"object","required":["productId","quantity"],"properties":{"productId":{"type":"string"},"quantity":{"type":"integer","minimum":1}}}`, func(c *oa.Call, a args) *oa.Envelope {
			p := s.find(a.ProductID)
			if p == nil || a.Quantity < 1 || p.Stock < a.Quantity+s.cart[who(c)][a.ProductID] {
				return oa.Refused(oa.ReasonUnavailable, "This one is out of stock.")
			}
			if s.cart[who(c)] == nil {
				s.cart[who(c)] = map[string]int{}
			}
			s.cart[who(c)][p.ID] += a.Quantity
			return oa.Done("cart@1", s.cartView(who(c)))
		}),
		tool("signin.start", oa.ToolMeta{When: "Send the person a code."}, obj, func(_ *oa.Call, a args) *oa.Envelope {
			if a.Phone == "" {
				return oa.Refused(oa.ReasonInvalid, "Which phone?")
			}
			s.code[a.Phone] = oa.NewKey()[:6]
			return oa.Done("", map[string]int{"digits": 6})
		}),
		tool("signin.verify", oa.ToolMeta{When: "Check the code."}, obj, func(_ *oa.Call, a args) *oa.Envelope {
			if a.Code == "" || s.code[a.Phone] != a.Code {
				return oa.Refused(oa.ReasonInvalid, "That is not the code.")
			}
			delete(s.code, a.Phone)
			return oa.Done("", map[string]string{"sub": a.Phone, "phone": a.Phone, "via": "business"})
		}),
		tool("checkout.quote", oa.ToolMeta{When: "The exact terms of the order.", Signin: "yes", Read: true, Key: "required", Out: "quote@1", Scope: "checkout"}, obj, func(c *oa.Call, _ args) *oa.Envelope {
			if len(s.cart[who(c)]) == 0 {
				return oa.Refused(oa.ReasonInvalid, "The cart is empty.")
			}
			q, err := s.srv.SealQuote(s.terms(who(c)))
			if err != nil {
				return oa.Refused(oa.ReasonBusy, "Try again in a moment.")
			}
			return oa.Done("quote@1", q)
		}),
		tool("checkout.start", oa.ToolMeta{When: "Place the order on the quoted terms.", Signin: "yes", Confirm: "yes", Key: "required", Out: "order@1", Scope: "checkout"}, obj, func(c *oa.Call, a args) *oa.Envelope {
			q, err := s.srv.OpenQuote(a.Quote)
			if err != nil || len(s.cart[who(c)]) == 0 {
				return oa.Refused("totals_changed", "Ask for the terms again.")
			}
			for id, n := range s.cart[who(c)] {
				s.find(id).Stock -= n
			}
			delete(s.cart, who(c))
			s.orders++
			id := fmt.Sprint(1000 + s.orders)
			return oa.Done("order@1", map[string]any{"id": id, "number": id, "status": "created", "date": time.Now().UTC().Format(time.RFC3339), "totals": q["totals"],
				"total": money(totalOf(q)), "links": []map[string]string{{"kind": "pay", "label": "Pay", "url": "https://shop.example/pay/" + id}}})
		}),
		tool("stock.notify", oa.ToolMeta{When: "Tell me when a product is back.", Confirm: "yes"}, `{"type":"object","required":["product"],"properties":{"product":{"type":"string"}}}`, func(c *oa.Call, a args) *oa.Envelope {
			if s.find(a.Product) == nil {
				return oa.Refused(oa.ReasonUnavailable, "There is no such product.")
			}
			s.waiting = append(s.waiting, c.Agent)
			return oa.Done("notice@1", map[string]string{"text": "We will tell you."})
		}),
	}
}

func totalOf(q map[string]any) int64 {
	b, _ := json.Marshal(q["totals"])
	var ts []struct {
		Type   string `json:"type"`
		Amount int64  `json:"amount"`
	}
	_ = json.Unmarshal(b, &ts)
	for _, t := range ts {
		if t.Type == "total" {
			return t.Amount
		}
	}
	return 0
}

// restock is the shop's own moment: nobody asked, something changed, and it speaks.
func (s *shop) restock(ctx context.Context, id string, n int) (news.Envelope, error) {
	s.mu.Lock()
	p := s.find(id)
	p.Stock += n
	data, _ := json.Marshal(p.view(s.base))
	waiting := append([]string{}, s.waiting...)
	s.mu.Unlock()
	e, err := news.Sign(news.Envelope{Type: news.ProductBack, About: news.About{Kind: "product", ID: id}, From: s.client.AgentURL, Audience: news.Public,
		Text: p.Title + " is back in stock.", Lang: "en", URL: s.base + "/p/" + id, Data: data}, s.id, time.Now())
	if err != nil {
		return e, err
	}
	if err := s.log.Add(e); err != nil {
		return e, err
	}
	for _, a := range waiting {
		site, err := s.client.Discover(ctx, a)
		if err != nil {
			return e, err
		}
		tool, args, key, err := news.DCPCall(e)
		if err != nil {
			return e, err
		}
		if _, err := s.client.Call(ctx, site, tool, args, oa.CallOptions{IdempotencyKey: key}); err != nil {
			return e, err
		}
	}
	m, err := news.Webhook(e, s.hook, s.secret, time.Now())
	if err != nil {
		return e, err
	}
	if o := (&news.Sender{AllowLocal: true}).Send(ctx, m); !o.Delivered {
		return e, errors.New("the plain receiver did not take it: " + o.Reason)
	}
	return e, nil
}

// ───────────────────────── the story ─────────────────────────

func price(n int64) string { return fmt.Sprintf("%d.%02d %s", n/100, n%100, currency) }

// Story runs the purchase and then the news, and stops at the first thing that does not hold.
func (w *World) Story(ctx context.Context) error {
	site, err := w.agent.Discover(ctx, w.ShopURL)
	if err != nil {
		return err
	}
	w.say("agent  reads the shop's signed document: %s", site.Doc.Name)
	call := func(tool string, args any, o oa.CallOptions, out any) (*oa.CallResult, error) {
		r, err := w.agent.Call(ctx, site, tool, args, o)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tool, err)
		}
		if e := r.StructuredContent; e == nil || e.Status != oa.StatusDone {
			return r, fmt.Errorf("%s was not done", tool)
		} else if out != nil {
			return r, json.Unmarshal(e.Data, out)
		}
		return r, nil
	}
	var found struct {
		Products []struct {
			ID, Title string
			InStock   bool
			Price     oaMoney
		}
	}
	if _, err := call("products.search", map[string]string{"q": "the"}, oa.CallOptions{Plain: true}, &found); err != nil {
		return err
	}
	for _, p := range found.Products {
		w.say("agent  finds %s, %s, %s", p.Title, price(p.Price.Amount), map[bool]string{true: "in stock", false: "out of stock"}[p.InStock])
	}
	const phone = "+358400000000"
	if _, err := call("signin.start", map[string]string{"phone": phone}, oa.CallOptions{}, nil); err != nil {
		return err
	}
	w.shop.mu.Lock()
	code := w.shop.code[phone] // in real life the person reads it on their phone and types it
	w.shop.mu.Unlock()
	var me oa.Claims
	if _, err := call("signin.verify", map[string]string{"phone": phone, "code": code}, oa.CallOptions{}, &me); err != nil {
		return err
	}
	w.say("person signs in at the shop with the shop's own code")
	if _, err := call("cart.add", map[string]any{"productId": "kettle", "quantity": 1}, oa.CallOptions{Identity: &me}, nil); err != nil {
		return err
	}
	q, err := call("checkout.quote", map[string]any{}, oa.CallOptions{Identity: &me, IdempotencyKey: oa.NewKey()}, nil)
	if err != nil {
		return err
	}
	terms, err := oa.VerifyQuote(site, q.StructuredContent.Data, time.Now())
	if err != nil {
		return err
	}
	w.say("shop   signs its terms: %s with delivery; the agent checks the signature", price(totalOf(terms)))
	w.say("person says yes")
	args := map[string]any{"quote": terms}
	once := oa.CallOptions{Identity: &me, IdempotencyKey: oa.NewKey()}
	var order, again struct {
		ID    string
		Links []struct{ Kind, URL string }
	}
	r, err := call("checkout.start", args, once, &order)
	if err != nil {
		return err
	}
	if _, err := oa.VerifyReceipt(w.shop.id.Public(), site.Endpoint.Host, w.AgentURL, "checkout.start", args, r); err != nil {
		return fmt.Errorf("the receipt: %w", err)
	}
	if len(order.Links) == 0 {
		return errors.New("the order has no pay link")
	}
	w.say("shop   places order %s, signs a receipt, and gives its own payment page: %s", order.ID, order.Links[0].URL)
	if _, err := call("checkout.start", args, once, &again); err != nil || again.ID != order.ID {
		return fmt.Errorf("a retry with the same key made order %q: %w", again.ID, err)
	}
	w.say("agent  asks again with the same key, as after a lost answer: still order %s", again.ID)
	if _, err := call("stock.notify", map[string]string{"product": "lamp"}, oa.CallOptions{IdempotencyKey: oa.NewKey()}, nil); err != nil {
		return err
	}
	w.say("agent  asks to be told when The Paper Lamp is back")
	w.say("")
	w.say("       now nobody asks anything, and the shop gets a delivery")
	since, err := w.agent.PollEvents(ctx, site, oa.EventPoll{Name: news.ProductBack})
	if err != nil {
		return err
	}
	e, err := w.shop.restock(ctx, "lamp", 3)
	if err != nil {
		return err
	}
	select {
	case got := <-w.heard:
		if got.ID != e.ID {
			return errors.New("the agent heard something else")
		}
		w.say("shop   calls the agent (DCP, signed): %s", got.Text)
	case <-ctx.Done():
		return errors.New("the agent heard nothing")
	}
	select {
	case line := <-w.plain:
		w.say("shop   posts a plain signed webhook; a receiver with no DCP in it reads:")
		w.say("       %s", line)
	case <-ctx.Done():
		return errors.New("the plain receiver heard nothing")
	}
	p, err := w.agent.PollEvents(ctx, site, oa.EventPoll{Name: news.ProductBack, Cursor: since.Cursor})
	if err != nil || len(p.Events) != 1 || p.Events[0].EventID != e.ID {
		return fmt.Errorf("MCP Events did not carry it: %d events, %v", len(p.Events), err)
	}
	w.say("shop   answers MCP's own events/poll with the same news, same id: %s", e.ID)
	return nil
}

type oaMoney struct{ Amount int64 }
