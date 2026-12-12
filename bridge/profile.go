package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// SefidStore is the profile the stores connected to Sefid speak (Ketabjam, the WooCommerce plugin): the store API's
// own bodies over DCP (apps/sefid/integrations/developers/sefid-api.md §10). It differs from DCP's commerce profile
// (spec §9) in five places, all read here: plain integer prices in the site's own currency with the currency on the
// cart; products.get answering {"products": [...]}; an address as {"fields": {"city", "address", …}};
// checkout.start answering {"orderId", "total", "currency", "payUrl"}; sign-in by phone, answering {"ok", "identity"}.
// Found by the first run against a real store (bridgeprobe on Ketabjam, 2026-12-11): every price came back empty.
const SefidStore = "io.github.sefiddev/sefid-store"

// sefidStore says whether the store declares Sefid's store profile.
func (b *Bridge) sefidStore(ctx context.Context) bool {
	site, err := b.Client.Discover(ctx, b.Store)
	return err == nil && slices.Contains(site.Doc.Profiles, SefidStore)
}

// PhoneOnly says whether the store signs buyers in by phone alone (Sefid's store profile).
func (b *Bridge) PhoneOnly(ctx context.Context) bool { return b.sefidStore(ctx) }

// UnmarshalJSON takes money@1 ({"amount", "currency"}) or a plain number in the store's currency.
func (m *Money) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '{' {
		type plain Money
		var p plain
		err := json.Unmarshal(data, &p)
		*m = Money(p)
		return err
	}
	if string(data) == "null" {
		return nil
	}
	var f float64
	if err := json.Unmarshal(data, &f); err != nil {
		return err
	}
	m.Amount = int64(math.Round(f))
	return nil
}

// Variant is one variant (DCP «variants», Sefid's store «variations»).
type Variant struct {
	ID         string            `json:"id"`
	Attributes map[string]string `json:"attributes"`
	Price      Money             `json:"price"`
	InStock    bool              `json:"inStock"`
}

// currency is the store's currency when its prices carry none: Sefid's store profile gives it on the cart, so an
// empty guest cart is read once an hour.
func (b *Bridge) currency(ctx context.Context) string {
	b.mu.Lock()
	if time.Since(b.curAt) < time.Hour {
		c := b.cur
		b.mu.Unlock()
		return c
	}
	b.mu.Unlock()
	e, err := b.call(ctx, "cart.get", nil, oa.CallOptions{Guest: newID()})
	if err != nil {
		return ""
	}
	var cart struct {
		Currency string `json:"currency"`
		Total    Money  `json:"total"`
	}
	_ = json.Unmarshal(e.Data, &cart)
	c := cart.Currency
	if c == "" {
		c = cart.Total.Currency
	}
	b.mu.Lock()
	b.cur, b.curAt = c, time.Now()
	b.mu.Unlock()
	return c
}

// priced fills the currency a store left out, and folds «variations» into «variants».
func (b *Bridge) priced(ctx context.Context, ps []Product) []Product {
	need := false
	for i := range ps {
		if len(ps[i].Variants) == 0 && len(ps[i].Variations) > 0 {
			ps[i].Variants, ps[i].Variations = ps[i].Variations, nil
		}
		if ps[i].Price.Currency == "" {
			need = true
		}
	}
	if !need {
		return ps
	}
	cur := b.currency(ctx)
	for i := range ps {
		p := &ps[i]
		if p.Price.Currency == "" {
			p.Price.Currency = cur
		}
		if p.SalePrice != nil && p.SalePrice.Currency == "" {
			p.SalePrice.Currency = cur
		}
		for j := range p.Variants {
			if p.Variants[j].Price.Currency == "" {
				p.Variants[j].Price.Currency = cur
			}
		}
	}
	return ps
}

// storeNo reads Sefid's store profile's {"ok": false, "error", "message"}, a «no» inside a done envelope.
func storeNo(data json.RawMessage) *StoreError {
	var r struct {
		OK      *bool  `json:"ok"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &r) == nil && r.OK != nil && !*r.OK {
		if r.Error == "" {
			r.Error = "refused"
		}
		return &StoreError{Code: r.Error, Text: r.Message, Store: r.Error}
	}
	return nil
}
