package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/sefiddev/dcp/go/oa"
)

// The DCP face: a store that speaks UCP, ACP or plain MCP, answered in DCP. The host brings the business's keys and
// where its sessions live (Business); the tools are the bridge's own. What such a store cannot do in DCP is said
// plainly: it has no sign-in of DCP's, so checkout.start answers `needs` with reason.continue, the store's own page
// (spec §6.1: every dead end gets a door).

// dcpRoutes adds the face, once the host gave the business its keys.
func (b *Bridge) dcpRoutes(m *http.ServeMux) {
	s := b.Business
	if s == nil {
		return
	}
	u, err := url.Parse(b.Base)
	if err != nil {
		return
	}
	s.Doc.Name, s.Doc.Endpoint = b.SiteName(context.Background()), b.Base+"/dcp"
	s.Doc.Profiles, s.Doc.Interventions = []string{oa.CommerceProfile}, []string{"continue"}
	s.Host, s.Path, s.Tools = u.Host, u.Path+"/dcp", b.dcpTools()
	m.HandleFunc("GET "+oa.WellKnown, s.ServeDiscovery)
	m.HandleFunc("GET /.well-known/dcp.json", s.ServeDiscovery)
	m.Handle("/dcp", s)
}

func schema(props string, need ...string) json.RawMessage {
	req := ""
	if len(need) > 0 {
		req = `,"required":["` + strings.Join(need, `","`) + `"]`
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + req + `}`)
}

func (b *Bridge) dcpTools() []oa.Tool {
	read := func(when, out string) oa.ToolMeta {
		return oa.ToolMeta{When: when, Public: true, Read: true, Out: out, Signin: "no", Confirm: "none"}
	}
	cart := func(when string) oa.ToolMeta {
		return oa.ToolMeta{When: when, Out: "cart@1", Signin: "no", Confirm: "none", Scope: "cart"}
	}
	const line = `"productId":{"type":"string"},"variantId":{"type":"string"},"quantity":{"type":"integer","minimum":1}`
	tool := func(name, about string, in json.RawMessage, m oa.ToolMeta, h func(context.Context, *oa.Call) (any, string, error)) oa.Tool {
		return oa.Tool{Def: oa.ToolDef{Name: name, Description: about, InputSchema: in}, Meta: m, Handle: func(ctx context.Context, c *oa.Call) (*oa.CallResult, error) {
			v, typ, err := h(ctx, c)
			if err != nil {
				return oa.Answer(b.dcpNo(err)), nil
			}
			if e, is := v.(*oa.Envelope); is {
				return oa.Answer(e), nil
			}
			return oa.Answer(oa.Done(typ, v)), nil
		}}
	}
	return []oa.Tool{
		tool("products.search", "Search the store's products.", schema(`"q":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":50}`, "q"), read("the person looks for something to buy", "product-list@1"),
			func(ctx context.Context, c *oa.Call) (any, string, error) {
				var in struct {
					Q     string `json:"q"`
					Limit int    `json:"limit"`
				}
				if json.Unmarshal(c.Args, &in) != nil || strings.TrimSpace(in.Q) == "" {
					return nil, "", errors.Join(ErrInvalid, errors.New("q"))
				}
				ps, err := b.Search(ctx, in.Q, in.Limit)
				return map[string]any{"products": orNone(ps)}, "product-list@1", err
			}),
		tool("products.get", "One product, or up to twenty by their ids.", schema(`"id":{"type":"string"},"ids":{"type":"array","items":{"type":"string"},"maxItems":20}`), read("the person asks about one product", "product@1"),
			func(ctx context.Context, c *oa.Call) (any, string, error) {
				var in struct {
					ID  string   `json:"id"`
					IDs []string `json:"ids"`
				}
				if json.Unmarshal(c.Args, &in) != nil || in.ID == "" && len(in.IDs) == 0 || len(in.IDs) > 20 {
					return nil, "", errors.Join(ErrInvalid, errors.New("id"))
				}
				if len(in.IDs) == 0 {
					p, err := b.Product(ctx, in.ID)
					return p, "product@1", err
				}
				list, none := []Product{}, []string{}
				for _, id := range in.IDs {
					p, err := b.Product(ctx, id)
					if errors.Is(err, ErrNotFound) {
						none = append(none, id)
					} else if err != nil {
						return nil, "", err
					} else {
						list = append(list, *p)
					}
				}
				return map[string]any{"products": list, "notFound": none}, "product-list@1", nil
			}),
		tool("cart.get", "The cart as it stands, with the store's own page to finish on.", schema(``), cart("the person asks what is in the cart"),
			func(ctx context.Context, c *oa.Call) (any, string, error) {
				o, err := b.guestCart(ctx, c)
				if err != nil {
					return nil, "", err
				}
				return cartOf(o), "cart@1", nil
			}),
		tool("cart.add", "Put products in the cart.", schema(line+`,"items":{"type":"array","maxItems":100,"items":{"type":"object","properties":{`+line+`},"required":["productId"]}}`), cart("the person wants to buy something"), b.dcpAdd),
		tool("cart.remove", "Take a line, or some of it, out of the cart.", schema(`"lineId":{"type":"string"},"quantity":{"type":"integer","minimum":1}`, "lineId"), cart("the person changed their mind about a product"), b.dcpRemove),
		tool("cart.clear", "Empty the cart.", schema(``), cart("the person wants to start again"),
			func(ctx context.Context, c *oa.Call) (any, string, error) {
				o, err := b.guestCart(ctx, c)
				if err != nil {
					return nil, "", err
				}
				o, err = b.emptyCart(ctx, o)
				return cartOf(o), "cart@1", err
			}),
		tool("checkout.handoff", "Give the buyer's email and address, so that the store's own page opens filled in; the answer is the cart with that page as «continue».",
			schema(`"email":{"type":"string"},"phone":{"type":"string"},"name":{"type":"string"},"address":{"type":"object"}`), cart("the person is ready to buy and gave their contact or address"), b.dcpHandoff),
		tool("checkout.start", "This store takes the order and the payment on its own page.", schema(`"addressId":{"type":"string"}`), oa.ToolMeta{When: "the person said yes to the order", Out: "order@1", Signin: "no", Confirm: "yes", Key: "required", Scope: "checkout"},
			func(ctx context.Context, c *oa.Call) (any, string, error) {
				o, err := b.guestCart(ctx, c)
				if err != nil {
					return nil, "", err
				}
				if len(o.Lines) == 0 {
					return nil, "", errors.Join(ErrInvalid, errors.New("the cart is empty"))
				}
				e := oa.Needs(oa.ReasonSignin, "The store takes the order and the payment on its own page.", cartOf(o))
				e.Reason.Continue, e.Reason.Severity = o.Continue, "requires_buyer_input"
				return e, "", nil
			}),
	}
}

func orNone(ps []Product) []Product {
	if ps == nil {
		return []Product{}
	}
	return ps
}

// dcpNo is a refusal in DCP's codes, in the store's own words when it gave some.
func (b *Bridge) dcpNo(err error) *oa.Envelope {
	var se *StoreError
	switch {
	case errors.Is(err, ErrNotFound):
		return oa.Refused(oa.ReasonInvalid, "The store has no such product.")
	case errors.As(err, &se):
		code := oa.ReasonRefused
		if strings.Contains(se.Code, "stock") || se.Code == oa.ReasonUnavailable {
			code = oa.ReasonUnavailable
		}
		return oa.Refused(code, se.Text)
	case errors.Is(err, ErrInvalid):
		return oa.Refused(oa.ReasonInvalid, strings.TrimSpace(strings.TrimPrefix(strings.ReplaceAll(err.Error(), "\n", ": "), ErrInvalid.Error()+":")))
	}
	e := oa.Refused(oa.ReasonBusy, "The store did not answer. Try again in a moment.")
	e.Reason.RetryAfter = 5
	return e
}

// guestCart is the checkout behind an agent's guest handle: one agent never reaches another's.
func (b *Bridge) guestCart(ctx context.Context, c *oa.Call) (*Checkout, error) {
	if c.Guest == "" {
		return nil, errors.Join(ErrInvalid, errors.New("a guest handle is needed: _meta[\""+oa.MetaGuest+"\"]"))
	}
	h := sha256.Sum256([]byte("dcp guest\x00" + b.Store + "\x00" + c.Agent + "\x00" + c.Guest))
	id := hex.EncodeToString(h[:16])
	if o, ok := b.load(ctx, id); ok {
		return o, nil
	}
	now := b.now()
	return &Checkout{ID: id, Status: "incomplete", Store: b.Store, Created: now, Updated: now}, nil
}

func (b *Bridge) emptyCart(ctx context.Context, o *Checkout) (*Checkout, error) {
	o, err := b.cancelTheirs(ctx, o)
	if err != nil {
		return o, err
	}
	o.Lines, o.Total, o.Totals, o.Theirs, o.Continue, o.Status = nil, 0, nil, "", "", "incomplete"
	return o, b.sessions().Put(ctx, o)
}

// wants is what is in a cart now, as an outside agent would ask for it.
func wants(o *Checkout) []Want {
	out := make([]Want, 0, len(o.Lines))
	for _, l := range o.Lines {
		out = append(out, Want{ProductID: l.ProductID, Quantity: l.Quantity})
	}
	return out
}

func (b *Bridge) dcpAdd(ctx context.Context, c *oa.Call) (any, string, error) {
	type item struct {
		ProductID string `json:"productId"`
		VariantID string `json:"variantId"`
		Quantity  int    `json:"quantity"`
	}
	var in struct {
		item
		Items []item `json:"items"`
	}
	if json.Unmarshal(c.Args, &in) != nil {
		return nil, "", errors.Join(ErrInvalid, errors.New("items"))
	}
	if len(in.Items) == 0 {
		in.Items = []item{in.item}
	}
	o, err := b.guestCart(ctx, c)
	if err != nil {
		return nil, "", err
	}
	defer b.lockCheckout(o.ID)()
	next := wants(o)
	for _, i := range in.Items {
		id := i.ProductID
		if i.VariantID != "" && i.VariantID != i.ProductID {
			id += ":" + i.VariantID
		}
		if i.Quantity == 0 {
			i.Quantity = 1
		}
		found := false
		for k := range next {
			if next[k].ProductID == id {
				next[k].Quantity, found = next[k].Quantity+i.Quantity, true
			}
		}
		if !found {
			next = append(next, Want{ProductID: id, Quantity: i.Quantity})
		}
	}
	if o, err = b.applyTheirs(ctx, o, Input{Items: next}); err != nil {
		return nil, "", err
	}
	return cartOf(o), "cart@1", nil
}

func (b *Bridge) dcpRemove(ctx context.Context, c *oa.Call) (any, string, error) {
	var in struct {
		LineID   string `json:"lineId"`
		Quantity int    `json:"quantity"`
	}
	if json.Unmarshal(c.Args, &in) != nil || in.LineID == "" {
		return nil, "", errors.Join(ErrInvalid, errors.New("lineId"))
	}
	o, err := b.guestCart(ctx, c)
	if err != nil {
		return nil, "", err
	}
	defer b.lockCheckout(o.ID)()
	var next []Want
	for _, l := range o.Lines {
		q := l.Quantity
		if l.ID == in.LineID || l.ID == "" && l.ProductID == in.LineID {
			if q -= in.Quantity; in.Quantity == 0 {
				q = 0
			}
		}
		if q > 0 {
			next = append(next, Want{ProductID: l.ProductID, Quantity: q})
		}
	}
	if len(next) == 0 {
		o, err = b.emptyCart(ctx, o)
	} else {
		o, err = b.applyTheirs(ctx, o, Input{Items: next})
	}
	if err != nil {
		return nil, "", err
	}
	return cartOf(o), "cart@1", nil
}

func (b *Bridge) dcpHandoff(ctx context.Context, c *oa.Call) (any, string, error) {
	var in struct {
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Name    string `json:"name"`
		Address *struct {
			Line      string `json:"line"`
			City      string `json:"city"`
			Region    string `json:"region"`
			Postcode  string `json:"postcode"`
			Country   string `json:"country"`
			Recipient string `json:"recipient"`
			Phone     string `json:"phone"`
		} `json:"address"`
	}
	if json.Unmarshal(c.Args, &in) != nil {
		return nil, "", errors.Join(ErrInvalid, errors.New("address"))
	}
	o, err := b.guestCart(ctx, c)
	if err != nil {
		return nil, "", err
	}
	defer b.lockCheckout(o.ID)()
	if len(o.Lines) == 0 {
		return nil, "", errors.Join(ErrInvalid, errors.New("the cart is empty"))
	}
	next := Input{Buyer: &Buyer{Email: in.Email, Phone: in.Phone, Name: in.Name}}
	if a := in.Address; a != nil {
		next.Address = &Address{Line: a.Line, City: a.City, Region: a.Region, Postcode: a.Postcode, Country: a.Country, Recipient: a.Recipient, Phone: a.Phone}
	}
	if o, err = b.apply(ctx, o, next); err != nil {
		return nil, "", err
	}
	return cartOf(o), "cart@1", nil
}
