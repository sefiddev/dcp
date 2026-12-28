package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// Any language in, every language out (2026-12-27, docs/plans/2026-12-27-any-protocol-in-four-out.md; Soroush: «هر سایتی که
// پروتکلش هر چی هست … دریافت کنیم و خروجی‌های ۴ پروتکل تحویل بدیم»). Until then a store had to speak DCP to be served here. Now
// one shape stands in the middle, DCP's own (product@1, cart@1): one reader for each language a store may speak on one
// side, one face for each language an agent may speak on the other. A fifth language is one reader and one face, not
// eight translators.

// Source is a store that does not speak DCP: what it sells, and its own checkout. The faces (UCP, ACP, MCP, A2A and DCP)
// do not know which language stands behind it.
type Source interface {
	Speaks() string // "ucp", "acp" or "mcp"
	Name(ctx context.Context) string
	Search(ctx context.Context, q string, limit int) ([]Product, error)
	Product(ctx context.Context, id string) (*Product, error) // ErrNotFound when the store has no such product
	// Open makes the store's own checkout; Change gives it the whole wish again (every line, the buyer, the address), as
	// UCP and ACP both replace what they had; Look is how it stands now.
	Open(ctx context.Context, in Input) (*Theirs, error)
	Change(ctx context.Context, id string, in Input) (*Theirs, error)
	Look(ctx context.Context, id string) (*Theirs, error) // nil: nothing new is known
	Drop(ctx context.Context, id string) error
}

// shows is a Source that knows whether its store tells what it sells at all: a store may take orders in UCP and keep its
// catalogue to itself (Wayfair, 2026-12-27), and ACP has none without the store's feed. Then no catalogue is promised.
type shows interface {
	Shows(ctx context.Context) bool
}

func (b *Bridge) shows(ctx context.Context) bool {
	s, ok := b.Source.(shows)
	return !ok || s.Shows(ctx)
}

// Theirs is a store's own checkout, as the store counted it, in the bridge's words.
type Theirs struct {
	ID       string // the store's own id; "" for a store that keeps none (the lines are then only a wish)
	Status   string // incomplete, requires_escalation, complete_in_progress, completed, canceled
	Lines    []Line
	Total    int64
	Totals   []Total
	Currency string
	// Continue is the https page where the buyer finishes: the store's own checkout, or the product's own page at a store
	// that has no other. The bridge never pays, so every purchase ends there.
	Continue string
	Order    string
	OrderURL string
	Note     string // what the store says is still missing
}

// told runs one call to a source and lets the host hear of it in DCP's words, so its metrics and the owner's record of
// what each agent did read the same whatever the store speaks.
func (b *Bridge) told(ctx context.Context, tool string, args any, run func() (any, error)) error {
	t0 := time.Now()
	data, err := run()
	took := time.Since(t0)
	if b.OnCall != nil {
		b.OnCall(ctx, tool, took, err)
	}
	if b.OnDone != nil {
		d := Done{Tool: tool, Args: args, Took: took, Err: err}
		if err == nil {
			d.Data, _ = json.Marshal(data)
		}
		b.OnDone(ctx, d)
	}
	return err
}

func (b *Bridge) searchTheirs(ctx context.Context, q string, limit int) (out []Product, err error) {
	err = b.told(ctx, "products.search", map[string]any{"q": q, "limit": limit}, func() (any, error) {
		ps, err := b.Source.Search(ctx, q, limit)
		for _, p := range ps {
			if strings.TrimSpace(p.ID) != "" && strings.TrimSpace(p.Title) != "" && p.Price.Amount >= 0 && len(out) < limit {
				out = append(out, p)
			}
		}
		return map[string]any{"products": out}, err
	})
	return out, err
}

func (b *Bridge) productTheirs(ctx context.Context, id string) (p *Product, err error) {
	err = b.told(ctx, "products.get", map[string]any{"id": id}, func() (any, error) {
		p, err = b.Source.Product(ctx, id)
		if err == nil && (p == nil || p.ID == "") {
			err = ErrNotFound
		}
		return p, err
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// checkLines refuses what no store would take, before anything is sent to one.
func checkLines(items []Want) error {
	if len(items) > MaxLines {
		return fmt.Errorf("%w: at most %d lines", ErrInvalid, MaxLines)
	}
	for _, w := range items {
		if w.ProductID == "" || w.Quantity <= 0 || w.Quantity > MaxQuantity || len(w.ProductID) > 200 {
			return fmt.Errorf("%w: a line needs an id and a quantity from 1 to %d", ErrInvalid, MaxQuantity)
		}
	}
	return nil
}

// applyTheirs is apply for a source: the buyer and the address are kept here and given to the store with every line, and
// what the store counted is what the agent sees.
func (b *Bridge) applyTheirs(ctx context.Context, c *Checkout, in Input) (*Checkout, error) {
	if err := checkLines(in.Items); err != nil {
		return nil, err
	}
	if in.Buyer != nil {
		c.Buyer.Email = cmp.Or(in.Buyer.Email, c.Buyer.Email)
		c.Buyer.Phone = cmp.Or(in.Buyer.Phone, c.Buyer.Phone)
		if in.Buyer.Name != "" {
			c.Buyer.Name, c.Buyer.First, c.Buyer.Last = in.Buyer.Name, in.Buyer.First, in.Buyer.Last
		}
	}
	if in.Address != nil && in.Address.Line != "" {
		c.Address = *in.Address
	}
	wish := Input{Items: in.Items}
	if len(wish.Items) == 0 {
		for _, l := range c.Lines {
			wish.Items = append(wish.Items, Want{ProductID: l.ProductID, Quantity: l.Quantity})
		}
	}
	if c.Buyer != (Buyer{}) {
		who := c.Buyer
		wish.Buyer = &who
	}
	if c.Address.Line != "" {
		to := c.Address
		wish.Address = &to
	}
	items := make([]map[string]any, 0, len(wish.Items))
	for _, w := range wish.Items {
		items = append(items, map[string]any{"productId": w.ProductID, "quantity": w.Quantity})
	}
	err := b.told(ctx, "cart.add", map[string]any{"items": items}, func() (any, error) {
		var t *Theirs
		var err error
		if c.Theirs == "" {
			t, err = b.Source.Open(ctx, wish)
		} else {
			t, err = b.Source.Change(ctx, c.Theirs, wish)
		}
		if err == nil {
			err = b.take(c, t)
		}
		return cartOf(c), err
	})
	if err != nil {
		return nil, err
	}
	c.Updated = b.now()
	return c, b.sessions().Put(ctx, c)
}

// take copies what the store counted into the checkout.
func (b *Bridge) take(c *Checkout, t *Theirs) error {
	if t == nil {
		return fmt.Errorf("%w: the store gave no checkout", ErrUnavailable)
	}
	if t.Continue != "" && !httpsPage(t.Continue) {
		t.Continue = "" // a page the buyer opens is https and carries nobody's password
	}
	c.Theirs, c.Status, c.Note = cmp.Or(t.ID, c.Theirs), cmp.Or(t.Status, "incomplete"), t.Note
	c.Continue = cmp.Or(t.Continue, c.Continue, b.storeOrigin())
	for i, l := range t.Lines { // a line read again keeps the id the agent knows it by
		for _, was := range c.Lines {
			if strings.HasPrefix(l.ProductID, ":") && l.ID != "" && l.ID == was.ID {
				t.Lines[i].ProductID = was.ProductID
			}
		}
	}
	if len(t.Lines) > 0 {
		c.Lines, c.Total, c.Totals, c.Currency = t.Lines, t.Total, t.Totals, cmp.Or(t.Currency, c.Currency)
	}
	c.Order, c.OrderURL = cmp.Or(t.Order, c.Order), cmp.Or(t.OrderURL, c.OrderURL)
	return nil
}

// httpsPage says whether a page may be given to a buyer: https and nobody's password in it (or this very machine, in a
// developer's hands, as oa.CheckFetchURL has it).
func httpsPage(raw string) bool { return oa.CheckFetchURL(raw) == nil }

// getTheirs asks the store how its checkout stands, at most once per PollEvery.
func (b *Bridge) getTheirs(ctx context.Context, c *Checkout) (*Checkout, error) {
	if c.Theirs == "" || c.Status == "completed" || c.Status == "canceled" || b.now().Sub(c.Polled) < b.pollEvery() {
		return c, nil
	}
	defer b.lockCheckout(c.ID)()
	c, ok := b.load(ctx, c.ID)
	if !ok {
		return nil, ErrNotFound
	}
	c.Polled = b.now()
	err := b.told(ctx, "orders.get", map[string]any{"id": c.Theirs}, func() (any, error) {
		t, err := b.Source.Look(ctx, c.Theirs)
		if err == nil && t != nil { // nil: the store tells nothing new
			err = b.take(c, t)
		}
		return cartOf(c), err
	})
	if errors.Is(err, ErrNotFound) { // the store let it go: what it was is still told, never a purchase that may come
		c.Status, c.Updated = "canceled", b.now()
	}
	_ = b.sessions().Put(ctx, c)
	return c, nil
}

func (b *Bridge) cancelTheirs(ctx context.Context, c *Checkout) (*Checkout, error) {
	if c.Theirs != "" && c.Status != "canceled" {
		err := b.told(ctx, "cart.clear", nil, func() (any, error) { return nil, b.Source.Drop(ctx, c.Theirs) })
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err // the store still holds it
		}
	}
	c.Status, c.Updated = "canceled", b.now()
	c.Buyer, c.Address, c.Note = Buyer{}, Address{}, ""
	return c, b.sessions().Put(ctx, c)
}

// cartOf is a checkout as DCP's cart@1, for the host's record and the DCP face.
func cartOf(c *Checkout) map[string]any {
	money := func(n int64) map[string]any { return map[string]any{"amount": n, "currency": c.Currency} }
	lines := make([]map[string]any, 0, len(c.Lines))
	for _, l := range c.Lines {
		pid, vid, _ := strings.Cut(l.ProductID, ":")
		line := map[string]any{"lineId": cmp.Or(l.ID, l.ProductID), "productId": pid, "title": l.Title, "quantity": l.Quantity, "price": money(l.Unit), "total": money(l.Total)}
		if vid != "" {
			line["variantId"] = vid
		}
		lines = append(lines, line)
	}
	out := map[string]any{"rev": c.Updated.UnixMilli(), "lines": lines, "total": money(c.Total)}
	if len(c.Totals) > 0 {
		out["totals"] = c.Totals
	}
	if c.Continue != "" {
		out["continue"] = c.Continue
	}
	return out
}

// whereToFinish is the page an agent gives its buyer: the store's own when it has one for this checkout, else the
// bridge's (there the buyer of a DCP store types its sign-in code first).
func (b *Bridge) whereToFinish(c *Checkout) string {
	if b.Source != nil || c.Continue != "" {
		return c.Continue
	}
	return b.ContinueURL(c.ID)
}

// howToFinish says the same in words.
func (b *Bridge) howToFinish(c *Checkout) string {
	if b.Source != nil || c.Continue != "" {
		return "The buyer finishes and pays on the store's own page: open continue_url."
	}
	return "The buyer confirms with the code the store sends and pays on the store's own page: open continue_url."
}

// theirPage sends a buyer who came to the bridge's page of a source's checkout on to the store's own.
func (b *Bridge) theirPage(w http.ResponseWriter, r *http.Request) {
	c, ok := b.load(r.Context(), r.PathValue("id"))
	if !ok || !httpsPage(c.Continue) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, c.Continue, http.StatusSeeOther)
}
