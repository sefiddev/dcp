package bridge

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// ACPVersion is the ACP the bridge speaks (agentic-commerce-protocol 2026-04-17, openapi.agentic_checkout.yaml).
const ACPVersion = "2026-04-17"

// acpAuth: ACP requires «Authorization: Bearer» and «API-Version»; with no ACPToken the ACP face is off.
func (b *Bridge) acpAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(b.ACPToken) // a token of spaces or with a stray newline is no token (bugs 547, 550)
		if token == "" {
			http.NotFound(w, r)
			return
		}
		// RFC 9110 §11.1: the scheme is case-insensitive and must be there (a bare token is not a bearer token), and a
		// 401 names the scheme it wants (bugs 35, 36)
		scheme, got, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="acp"`)
			acpFail(w, http.StatusUnauthorized, "invalid_request", "unauthorized", "A valid bearer token is required.")
			return
		}
		if v := r.Header.Get("API-Version"); v == "" {
			acpFail(w, http.StatusBadRequest, "invalid_request", "missing_api_version", "API-Version is required; supported: "+ACPVersion+".")
			return
		} else if v != ACPVersion { // another version's meaning is never served as this one (bugs 551, 618)
			acpFail(w, http.StatusBadRequest, "invalid_request", "unsupported_api_version", "Supported API-Version: "+ACPVersion+".")
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("Idempotency-Key") == "" {
			acpFail(w, http.StatusBadRequest, "invalid_request", "idempotency_key_required", "Idempotency-Key is required on POST.")
			return
		}
		h(w, r)
	}
}

// acpStatus is a checkout's status in ACP's words: «incomplete» is ACP's not_ready_for_payment (bug 44), as the
// bench's ACP server says it; the others are ACP's own words already.
func acpStatus(s string) string {
	if s == "incomplete" {
		return "not_ready_for_payment"
	}
	return s
}

func acpFail(w http.ResponseWriter, status int, typ, code, msg string) {
	writeJSON(w, status, map[string]any{"type": typ, "code": code, "message": msg})
}

func acpErr(w http.ResponseWriter, err error) {
	var se *StoreError
	switch {
	case errors.Is(err, ErrNotFound):
		acpFail(w, 404, "invalid_request", "not_found", "No such checkout session.")
	case errors.As(err, &se):
		acpFail(w, 422, "invalid_request", se.Code, se.Text)
	case errors.Is(err, ErrInvalid):
		acpFail(w, 422, "invalid_request", "invalid", err.Error())
	default:
		acpFail(w, 502, "service_unavailable", "store_unavailable", err.Error())
	}
}

type acpIn struct {
	LineItems []struct {
		ID       string `json:"id"`
		Quantity int    `json:"quantity"`
	} `json:"line_items"`
	Buyer *struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Phone     string `json:"phone_number"`
	} `json:"buyer"`
	FulfillmentDetails *struct {
		Name    string `json:"name"`
		Phone   string `json:"phone_number"`
		Email   string `json:"email"`
		Address *struct {
			LineOne    string `json:"line_one"`
			LineTwo    string `json:"line_two"`
			City       string `json:"city"`
			State      string `json:"state"`
			Country    string `json:"country"`
			PostalCode string `json:"postal_code"`
		} `json:"address"`
	} `json:"fulfillment_details"`
}

func (a acpIn) input() Input {
	var in Input
	in.NoLines = a.LineItems != nil && len(a.LineItems) == 0
	for _, l := range a.LineItems {
		in.Items = append(in.Items, Want{ProductID: l.ID, Quantity: l.Quantity})
	}
	if a.Buyer != nil {
		in.Buyer = &Buyer{Email: a.Buyer.Email, Phone: a.Buyer.Phone, Name: joinName(a.Buyer.FirstName, a.Buyer.LastName), First: a.Buyer.FirstName, Last: a.Buyer.LastName}
	}
	if f := a.FulfillmentDetails; f != nil {
		if in.Buyer == nil && (f.Email != "" || f.Phone != "") {
			in.Buyer = &Buyer{Email: f.Email, Phone: f.Phone, Name: f.Name}
		}
		if f.Address != nil && f.Address.LineOne != "" {
			line := f.Address.LineOne
			if f.Address.LineTwo != "" {
				line += ", " + f.Address.LineTwo
			}
			in.Address = &Address{Line: line, City: f.Address.City, Region: f.Address.State, Postcode: f.Address.PostalCode, Country: f.Address.Country}
		}
	}
	return in
}

func (b *Bridge) acpSession(c *Checkout) map[string]any {
	cur := strings.ToLower(c.Currency)
	lines := []any{}
	var sub int64
	for _, l := range c.Lines {
		sub += l.Total
		lines = append(lines, map[string]any{"id": l.ID, "item": map[string]any{"id": l.ProductID, "name": l.Title, "unit_amount": l.Unit}, "quantity": l.Quantity,
			"name": l.Title, "unit_amount": l.Unit, "totals": []any{map[string]any{"type": "subtotal", "display_text": "Subtotal", "amount": l.Total}}})
	}
	out := map[string]any{
		"id": c.ID, "status": acpStatus(c.Status), "currency": cur, "line_items": lines, "capabilities": map[string]any{},
		"totals":              []any{map[string]any{"type": "subtotal", "display_text": "Subtotal", "amount": sub}, map[string]any{"type": "total", "display_text": "Total", "amount": c.Total}},
		"fulfillment_options": []any{}, "messages": []any{}, "links": b.termsLinks("terms_of_use"),
	}
	if t := mappedTotals(c, true); t != nil {
		out["totals"] = t // the store's own discount, delivery and tax lines (DCP §9.3)
	}
	if c.Buyer.Email != "" || c.Buyer.Phone != "" { // a phone-only buyer reads back too (bug 787)
		first, last := c.Buyer.First, c.Buyer.Last
		if first == "" && last == "" {
			first = c.Buyer.Name
		}
		out["buyer"] = map[string]any{"email": c.Buyer.Email, "first_name": first, "last_name": last, "phone_number": c.Buyer.Phone}
	}
	if c.Address.Line != "" {
		out["fulfillment_details"] = map[string]any{"name": c.Buyer.Name, "address": map[string]any{"line_one": c.Address.Line, "city": c.Address.City, "state": c.Address.Region, "postal_code": c.Address.Postcode, "country": c.Address.Country}}
	}
	if c.Status == "requires_escalation" || c.Status == "complete_in_progress" {
		out["continue_url"] = b.whereToFinish(c)
		out["messages"] = []any{map[string]any{"type": "info", "content_type": "plain",
			"content": b.howToFinish(c)},
			// the store tells delivery options only to a signed-in buyer (DCP delivery.options is signin yes), and the
			// buyer signs in on that page: so fulfillment_options stays empty here, and the agent is told why (bug 41)
			map[string]any{"type": "info", "code": "fulfillment_on_store_page", "content_type": "plain",
				"content": "Delivery options and their price are chosen on the store's own page, after the buyer signs in; a selected_fulfillment_options sent here is not used."}}
	}
	if c.Status == "incomplete" && c.Continue != "" {
		out["continue_url"] = c.Continue
	}
	if c.Order != "" {
		out["order"] = map[string]any{"id": c.Order, "checkout_session_id": c.ID}
		if c.OrderURL != "" {
			out["order"].(map[string]any)["permalink_url"] = c.OrderURL
		}
	}
	return out
}

func (b *Bridge) acpCreate(w http.ResponseWriter, r *http.Request) {
	var in acpIn
	if err := readJSON(r, &in); err != nil {
		acpErr(w, errors.Join(ErrInvalid, err))
		return
	}
	c, err := b.Create(r.Context(), in.input())
	if err != nil {
		acpErr(w, err)
		return
	}
	writeJSON(w, 201, b.acpSession(c))
}

func (b *Bridge) acpGet(w http.ResponseWriter, r *http.Request) {
	c, err := b.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		acpErr(w, err)
		return
	}
	writeJSON(w, 200, b.acpSession(c))
}

func (b *Bridge) acpUpdate(w http.ResponseWriter, r *http.Request) {
	var in acpIn
	if err := readJSON(r, &in); err != nil {
		acpErr(w, errors.Join(ErrInvalid, err))
		return
	}
	c, err := b.Update(r.Context(), r.PathValue("id"), in.input())
	if err != nil {
		acpErr(w, err)
		return
	}
	writeJSON(w, 200, b.acpSession(c))
}

func (b *Bridge) acpComplete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		acpIn
		Payment json.RawMessage `json:"payment_data"`
	}
	if err := readJSON(r, &in); err != nil {
		acpFail(w, http.StatusBadRequest, "invalid_request", "invalid_json", "The body is not JSON.")
		return
	}
	if err := b.completeWith(r.Context(), r.PathValue("id"), in.acpIn.input()); err != nil { // bug 1132
		acpErr(w, err)
		return
	}
	c, err := b.Complete(r.Context(), r.PathValue("id"))
	if err != nil {
		acpErr(w, err)
		return
	}
	out := b.acpSession(c)
	if len(in.Payment) > 0 && string(in.Payment) != "null" {
		// the bridge never takes a payment credential (DCP never lets an agent pay): say so, so the agent does not
		// believe it paid (bug 39)
		out["messages"] = append(out["messages"].([]any), map[string]any{"type": "warning", "code": "payment_not_accepted", "content_type": "plain",
			"content": "payment_data was not used: this store takes payment only on its own page, at continue_url."})
	}
	writeJSON(w, 200, out)
}

// acpDiscovery is ACP's discovery document (/.well-known/acp.json), as the bench's ACP server serves it (bug 40).
func (b *Bridge) acpDiscovery(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(b.ACPToken) == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, 200, map[string]any{"protocol": map[string]any{"name": "acp", "version": ACPVersion, "supported_versions": []string{ACPVersion}}, "api_base_url": b.Base,
		"transports": []string{"rest"}, "capabilities": map[string]any{"services": []string{"checkout"}}})
}

func (b *Bridge) acpCancel(w http.ResponseWriter, r *http.Request) {
	c, err := b.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		acpErr(w, err)
		return
	}
	writeJSON(w, 200, b.acpSession(c))
}
