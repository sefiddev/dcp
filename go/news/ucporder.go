package news

import (
	"encoding/json"
	"errors"

	"github.com/sefiddev/dcp/go/oa"
)

// UCPVersion is the UCP release this mapping was written from.
const UCPVersion = "2026-08-25"

type dcpOrder struct {
	ID        string `json:"id"`
	Number    any    `json:"number"`
	Permalink string `json:"permalink"`
	Total     struct {
		Currency string `json:"currency"`
	} `json:"total"`
	Totals []struct {
		Type   string `json:"type"`
		Label  string `json:"label"`
		Amount int64  `json:"amount"`
	} `json:"totals"`
	Lines []struct {
		LineID    string `json:"lineId"`
		ProductID string `json:"productId"`
		Title     string `json:"title"`
		Quantity  struct {
			Ordered   int64 `json:"ordered"`
			Current   int64 `json:"current"`
			Fulfilled int64 `json:"fulfilled"`
		} `json:"quantity"`
		Price json.RawMessage `json:"price"`
		Total json.RawMessage `json:"total"`
	} `json:"lines"`
	Fulfillments []struct {
		ID             string    `json:"id"`
		Type           string    `json:"type"`
		Carrier        string    `json:"carrier"`
		TrackingNumber string    `json:"trackingNumber"`
		TrackingURL    string    `json:"trackingUrl"`
		Lines          []lineQty `json:"lines"`
		Events         []struct {
			Type        string `json:"type"`
			At          string `json:"at"`
			Description string `json:"description"`
		} `json:"events"`
	} `json:"fulfillments"`
	Adjustments []struct {
		ID          string    `json:"id"`
		Type        string    `json:"type"`
		Status      string    `json:"status"`
		At          string    `json:"at"`
		Amount      *int64    `json:"amount"`
		Description string    `json:"description"`
		Lines       []lineQty `json:"lines"`
	} `json:"adjustments"`
}

type lineQty struct {
	LineID   string `json:"lineId"`
	Quantity int64  `json:"quantity"`
}

func minor(raw json.RawMessage) (int64, bool) {
	var n int64
	if json.Unmarshal(raw, &n) == nil && len(raw) > 0 {
		return n, true
	}
	var m struct {
		Amount *int64 `json:"amount"`
	}
	if json.Unmarshal(raw, &m) == nil && m.Amount != nil {
		return *m.Amount, true
	}
	return 0, false
}

// UCPOrder turns a DCP order@1 with its §9.3 fields into UCP's order, for UCPOrderWebhook. checkoutID is the UCP
// checkout the order came from. UCP requires the whole order each time, so an order@1 without its page, typed totals or
// lines is refused here and never filled in with guesses.
func UCPOrder(order json.RawMessage, checkoutID string) (json.RawMessage, error) {
	var o dcpOrder
	if err := json.Unmarshal(order, &o); err != nil {
		return nil, errors.New("dcp news: not an order@1")
	}
	if o.ID == "" || checkoutID == "" || oa.CheckFetchURL(o.Permalink) != nil || o.Total.Currency == "" || len(o.Lines) == 0 || len(o.Totals) == 0 {
		return nil, errors.New("dcp news: UCP needs the order's id, checkout, page, currency, lines and typed totals")
	}
	type obj = map[string]any
	names := map[string]string{"delivery": "fulfillment", "subtotal": "subtotal", "items_discount": "items_discount", "discount": "discount", "tax": "tax", "fee": "fee", "total": "total"}
	totals := []obj{}
	for _, t := range o.Totals {
		if t.Type == "amount_refunded" { // UCP says refunds in adjustments, never as a total
			continue
		}
		n, known := names[t.Type]
		if !known {
			if t.Label == "" {
				return nil, errors.New("dcp news: a total of the business's own type needs its label")
			}
			n = t.Type
		}
		if (n == "discount" || n == "items_discount") && t.Amount == 0 {
			continue // UCP takes a discount row only below zero
		}
		row := obj{"type": n, "amount": t.Amount}
		if t.Label != "" {
			row["display_text"] = t.Label
		}
		totals = append(totals, row)
	}
	qty := func(ls []lineQty, sign int64) []obj {
		out := []obj{}
		for _, l := range ls {
			out = append(out, obj{"id": l.LineID, "quantity": sign * l.Quantity})
		}
		return out
	}
	lines := []obj{}
	for _, l := range o.Lines {
		price, okP := minor(l.Price)
		total, okT := minor(l.Total)
		if l.LineID == "" || l.ProductID == "" || !okP || !okT {
			return nil, errors.New("dcp news: UCP needs every line's id, product, price and total")
		}
		q := l.Quantity
		status := "processing"
		switch {
		case q.Current == 0:
			status = "removed"
		case q.Fulfilled == q.Current:
			status = "fulfilled"
		case q.Fulfilled > 0:
			status = "partial"
		}
		lines = append(lines, obj{"id": l.LineID, "item": obj{"id": l.ProductID, "title": l.Title, "price": price},
			"quantity": obj{"original": q.Ordered, "total": q.Current, "fulfilled": q.Fulfilled},
			"totals":   []obj{{"type": "subtotal", "amount": price * q.Current}, {"type": "total", "amount": total}}, "status": status})
	}
	events := []obj{}
	for _, f := range o.Fulfillments {
		for i, ev := range f.Events {
			x := obj{"id": f.ID + "-" + itoa(i+1), "occurred_at": ev.At, "type": ev.Type, "line_items": qty(f.Lines, 1)}
			for k, v := range map[string]string{"carrier": f.Carrier, "tracking_number": f.TrackingNumber, "tracking_url": f.TrackingURL, "description": ev.Description} {
				if v != "" {
					x[k] = v
				}
			}
			events = append(events, x)
		}
	}
	out := obj{"ucp": obj{"version": UCPVersion, "capabilities": obj{"dev.ucp.shopping.order": []obj{{"version": UCPVersion}}}},
		"id": o.ID, "checkout_id": checkoutID, "permalink_url": o.Permalink, "currency": o.Total.Currency,
		"line_items": lines, "fulfillment": obj{"events": events}, "totals": totals}
	if s, ok := o.Number.(string); ok && s != "" {
		out["label"] = s
	}
	adj := []obj{}
	for _, a := range o.Adjustments {
		sign := int64(-1)
		if a.Type == "exchange" {
			sign = 1
		}
		x := obj{"id": a.ID, "type": a.Type, "occurred_at": a.At, "status": a.Status}
		if len(a.Lines) > 0 {
			x["line_items"] = qty(a.Lines, sign)
		}
		if a.Amount != nil {
			n := *a.Amount
			if n > 0 && a.Type != "price_adjustment" && a.Type != "exchange" {
				n = -n // DCP counts what was given back as a positive amount, UCP as money leaving
			}
			x["totals"] = []obj{{"type": "total", "amount": n}}
		}
		if a.Description != "" {
			x["description"] = a.Description
		}
		adj = append(adj, x)
	}
	if len(adj) > 0 {
		out["adjustments"] = adj
	}
	return json.Marshal(out)
}
