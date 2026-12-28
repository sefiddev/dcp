package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ACP reads a store that speaks ACP. ACP is a private door: the store gives its caller a bearer token, so this reader
// needs one from the store's owner. It also has no search of its own: what the store sells is in its product feed (Feed),
// the file the store already makes for ChatGPT or for Google; without it the host's own knowledge of the store answers
// (Shelf).
type ACP struct {
	Base  string // where the checkout API stands («api_base_url»), https://shop/acp
	Token string // the bearer the store gave us
	Shop  string // the store's home page, for a buyer whom the store gives no page of its own
	Title string // the store's name
	Feed  *Feed  // what it sells; nil: ErrNoCatalog
	// Currency is what the store sells in, which ACP asks for in every new session; "": the feed's
	Currency string
	HTTP     *http.Client
}

// Speaks says which language the store speaks.
func (a *ACP) Speaks() string { return "acp" }

// Name is the store's name.
func (a *ACP) Name(context.Context) string {
	return cmp.Or(a.Title, strings.TrimPrefix(hostOf(cmp.Or(a.Shop, a.Base)), "www."))
}

// Shows says whether the store tells what it sells.
func (a *ACP) Shows(context.Context) bool { return a.Feed != nil }

// Search looks in the store's feed.
func (a *ACP) Search(ctx context.Context, q string, limit int) ([]Product, error) {
	if a.Feed == nil {
		return nil, ErrNoCatalog
	}
	return a.Feed.Search(ctx, q, limit)
}

// Product finds one product of the feed.
func (a *ACP) Product(ctx context.Context, id string) (*Product, error) {
	if a.Feed == nil {
		return nil, ErrNoCatalog
	}
	return a.Feed.Product(ctx, id)
}

func (a *ACP) call(ctx context.Context, method, path string, body any) ([]byte, error) {
	h := http.Header{"Authorization": {"Bearer " + a.Token}, "Api-Version": {ACPVersion}, "Request-Id": {newID()}, "Timestamp": {time.Now().UTC().Format(time.RFC3339)}}
	if method == http.MethodPost {
		h.Set("Idempotency-Key", newID())
		if body == nil {
			body = map[string]any{}
		}
	}
	out, _, err := from{hc: a.HTTP}.send(ctx, method, strings.TrimRight(a.Base, "/")+path, body, h)
	var no *httpNo
	if !errors.As(err, &no) {
		return out, err
	}
	var e struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
		Param   string `json:"param"`
	}
	_ = json.Unmarshal(no.Body, &e)
	switch {
	case no.Status == http.StatusNotFound:
		return nil, ErrNotFound
	case no.Status == http.StatusUnauthorized || no.Status == http.StatusForbidden:
		return nil, fmt.Errorf("%w: the store does not accept our key", ErrUnavailable)
	case no.Status < 500 && e.Message != "":
		return nil, &StoreError{Code: cmp.Or(e.Code, "refused"), Text: clip(e.Message), Field: e.Param}
	}
	return nil, fmt.Errorf("%w: %v", ErrUnavailable, no)
}

// itemOf is the id ACP buys by: the feed's own, which names the variant when there is one.
func itemOf(id string) string {
	p, v := cutID(id)
	return cmp.Or(v, p)
}

// currency is what a new session is opened in.
func (a *ACP) currency(ctx context.Context, in Input) string {
	if a.Currency == "" && len(in.Items) > 0 {
		if p, _ := a.Product(ctx, in.Items[0].ProductID); p != nil {
			return p.Price.Currency
		}
	}
	return a.Currency
}

func (a *ACP) wish(ctx context.Context, in Input) (map[string]any, map[string]string) {
	lines, names := []any{}, map[string]string{}
	for _, w := range in.Items {
		id := itemOf(w.ProductID)
		names[id] = w.ProductID
		lines = append(lines, map[string]any{"id": id, "quantity": w.Quantity})
	}
	// «capabilities» is the agent's own side of ACP's bargain: this one can take the buyer to a page, and nothing else
	w := map[string]any{"line_items": lines, "capabilities": map[string]any{"interventions": map[string]any{"supported": []string{}}}}
	if c := a.currency(ctx, in); c != "" {
		w["currency"] = strings.ToLower(c)
	}
	first, last, name, email, phone := "", "", "", "", ""
	if b := in.Buyer; b != nil {
		if first, last = b.First, b.Last; first == "" && last == "" {
			first, last, _ = strings.Cut(b.Name, " ")
		}
		name, email, phone = b.Name, b.Email, b.Phone
		who := map[string]any{}
		for k, v := range map[string]string{"first_name": first, "last_name": last, "email": email, "phone_number": phone} {
			if v != "" {
				who[k] = v
			}
		}
		w["buyer"] = who
	}
	if d := in.Address; d != nil {
		f := map[string]any{"name": cmp.Or(d.Recipient, name), "address": map[string]any{"name": cmp.Or(d.Recipient, name), "line_one": d.Line, "city": d.City, "state": d.Region, "postal_code": d.Postcode, "country": d.Country}}
		if p := cmp.Or(d.Phone, phone); p != "" {
			f["phone_number"] = p
		}
		if email != "" {
			f["email"] = email
		}
		w["fulfillment_details"] = f
	}
	return w, names
}

// Open makes the store's own checkout.
func (a *ACP) Open(ctx context.Context, in Input) (*Theirs, error) {
	w, names := a.wish(ctx, in)
	body, err := a.call(ctx, http.MethodPost, "/checkout_sessions", w)
	if err != nil {
		return nil, err
	}
	return a.theirs(ctx, body, names)
}

// Change gives the store the whole wish again.
func (a *ACP) Change(ctx context.Context, id string, in Input) (*Theirs, error) {
	w, names := a.wish(ctx, in)
	body, err := a.call(ctx, http.MethodPost, "/checkout_sessions/"+url.PathEscape(id), w)
	if errors.Is(err, ErrNotFound) {
		return a.Open(ctx, in)
	}
	if err != nil {
		return nil, err
	}
	return a.theirs(ctx, body, names)
}

// Look reads the checkout as it stands.
func (a *ACP) Look(ctx context.Context, id string) (*Theirs, error) {
	body, err := a.call(ctx, http.MethodGet, "/checkout_sessions/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	return a.theirs(ctx, body, nil)
}

// Drop cancels it.
func (a *ACP) Drop(ctx context.Context, id string) error {
	_, err := a.call(ctx, http.MethodPost, "/checkout_sessions/"+url.PathEscape(id)+"/cancel", nil)
	return err
}

func (a *ACP) theirs(ctx context.Context, body []byte, names map[string]string) (*Theirs, error) {
	var s struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Currency string `json:"currency"`
		Lines    []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Item struct {
				ID         string      `json:"id"`
				Name       string      `json:"name"`
				Quantity   int         `json:"quantity"`
				UnitAmount json.Number `json:"unit_amount"`
			} `json:"item"`
			Quantity   int         `json:"quantity"`
			UnitAmount json.Number `json:"unit_amount"`
			Total      json.Number `json:"total"`
			Totals     []ucpTotal  `json:"totals"`
		} `json:"line_items"`
		Totals   []ucpTotal `json:"totals"`
		Continue string     `json:"continue_url"`
		Messages []struct {
			Type    string `json:"type"`
			Content string `json:"content"`
		} `json:"messages"`
		Order struct {
			ID        string `json:"id"`
			Permalink string `json:"permalink_url"`
		} `json:"order"`
	}
	if json.Unmarshal(body, &s) != nil || s.ID == "" {
		return nil, fmt.Errorf("%w: it did not answer with an ACP checkout session", ErrUnavailable)
	}
	t := &Theirs{ID: s.ID, Currency: strings.ToUpper(s.Currency), Order: s.Order.ID, Continue: s.Continue}
	if httpsPage(s.Order.Permalink) {
		t.OrderURL = s.Order.Permalink
	}
	switch s.Status {
	case "completed", "canceled", "complete_in_progress":
		t.Status = s.Status
	case "in_progress", "pending_approval":
		t.Status = "complete_in_progress"
	case "expired":
		t.Status = "canceled"
	case "ready_for_payment", "requires_escalation", "authentication_required":
		t.Status = "requires_escalation" // the agent could pay here with a delegated card; the bridge never does
	default:
		t.Status = "incomplete"
	}
	for _, l := range s.Lines {
		q := max(l.Quantity, l.Item.Quantity, 1)
		o := Line{ID: l.ID, ProductID: cmp.Or(names[l.Item.ID], ":"+idOut.Replace(l.Item.ID)), Title: cmp.Or(l.Name, l.Item.Name), Quantity: q}
		o.Unit, _ = cmp.Or(l.UnitAmount, l.Item.UnitAmount).Int64()
		if n, has := totalOf(l.Totals, "total", "subtotal", "items_base_amount"); has {
			o.Total = n
		} else if n, err := l.Total.Int64(); err == nil {
			o.Total = n
		} else {
			o.Total = o.Unit * int64(q)
		}
		if o.Unit == 0 {
			o.Unit = o.Total / int64(q)
		}
		if p, _ := a.Product(ctx, cmp.Or(names[l.Item.ID], idOut.Replace(l.Item.ID))); p != nil {
			o.Title = cmp.Or(o.Title, p.Title) // ACP's line often carries no words
			if !httpsPage(t.Continue) && httpsPage(p.URL) {
				t.Continue = p.URL // most ACP stores have no page for a half-made purchase: the product's own
			}
		}
		t.Lines = append(t.Lines, o)
	}
	t.Total, _ = totalOf(s.Totals, "total", "subtotal")
	for _, x := range s.Totals {
		n, _ := x.Amount.Int64()
		t.Totals = append(t.Totals, dcpTotalOf(x, n))
	}
	for _, m := range s.Messages {
		if m.Type == "error" && t.Note == "" {
			t.Note = clip(m.Content)
		}
	}
	if !httpsPage(t.Continue) && httpsPage(a.Shop) {
		t.Continue = a.Shop
	}
	return t, nil
}
