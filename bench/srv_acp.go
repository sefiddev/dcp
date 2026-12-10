// An ACP merchant at spec 2026-04-17 (github.com/agentic-commerce-protocol/agentic-commerce-protocol,
// spec/2026-04-17/openapi/openapi.agentic_checkout.yaml), over the shared store: discovery (/.well-known/acp.json),
// POST /checkout_sessions, GET and POST /checkout_sessions/{id}, POST …/complete. Required headers as the OpenAPI
// states: Authorization (Bearer), API-Version on every call, Idempotency-Key on every POST (cached; a changed body is
// 422 idempotency_conflict). ACP defines no product lookup and no order read: the catalog is a feed, the order comes
// with complete and later by webhook; those rows say «not in the spec», never a number.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

const acpVersion = "2026-04-17"

type acpServer struct {
	st     *Store
	origin string
	token  string
	idemMu sync.Mutex
	idem   map[string]idemEntry
}

func (a *acpServer) session(c *Checkout) map[string]any {
	lines := []any{}
	for _, l := range c.Lines {
		t := l.Unit * int64(l.Quantity)
		lines = append(lines, map[string]any{"id": l.ID, "item": map[string]any{"id": l.ProductID, "quantity": l.Quantity}, "quantity": l.Quantity,
			"totals": []any{map[string]any{"type": "subtotal", "display_text": "Subtotal", "amount": t}}})
	}
	status := map[string]string{"incomplete": "not_ready_for_payment", "ready_for_complete": "ready_for_payment", "completed": "completed"}[c.Status]
	out := map[string]any{
		"id": c.ID, "status": status, "currency": "eur", "line_items": lines,
		"totals":              []any{map[string]any{"type": "fulfillment", "display_text": "Shipping", "amount": c.Shipping}, map[string]any{"type": "total", "display_text": "Total", "amount": c.Total}},
		"fulfillment_options": []any{map[string]any{"type": "shipping", "id": "std", "title": "Standard", "totals": []any{map[string]any{"type": "total", "amount": 490}}}},
		"messages":            []any{}, "links": []any{map[string]any{"type": "terms_of_use", "url": a.origin + "/terms"}},
		"capabilities": map[string]any{"payment": map[string]any{"handlers": []any{}}},
	}
	if c.Email != "" {
		out["buyer"] = map[string]any{"email": c.Email, "first_name": c.Name}
	}
	if c.OrderID != "" {
		out["order"] = map[string]any{"id": c.OrderID, "checkout_session_id": c.ID, "permalink_url": a.origin + "/orders/" + c.OrderID}
	}
	return out
}

func acpErr(status int, code, msg string) (int, any) {
	return status, map[string]any{"type": "invalid_request", "code": code, "message": msg}
}

func (a *acpServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/.well-known/acp.json" {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		writeJSONStatus(w, 200, map[string]any{"protocol": map[string]any{"name": "acp", "version": acpVersion}, "api_base_url": a.origin,
			"transports": []string{"rest"}, "capabilities": map[string]any{"services": []string{"checkout"}}})
		return
	}
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("Authorization") != "Bearer "+a.token {
		writeJSONStatus(w, 401, map[string]any{"type": "invalid_request", "code": "unauthorized", "message": "bearer token"})
		return
	}
	if r.Header.Get("API-Version") == "" {
		writeJSONStatus(w, 400, map[string]any{"type": "invalid_request", "code": "missing", "message": "API-Version"})
		return
	}
	key := r.Header.Get("Idempotency-Key")
	post := r.Method == http.MethodPost
	sum := sha256.Sum256(body)
	if post {
		if key == "" {
			writeJSONStatus(w, 400, map[string]any{"type": "invalid_request", "code": "idempotency_key_required", "message": "Idempotency-Key"})
			return
		}
		a.idemMu.Lock()
		e, seen := a.idem[key]
		a.idemMu.Unlock()
		if seen {
			if e.digest != string(sum[:]) {
				writeJSONStatus(w, 422, map[string]any{"type": "invalid_request", "code": "idempotency_conflict", "message": "changed body"})
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(e.status)
			_, _ = w.Write(e.body)
			return
		}
	}
	var status int
	var out any
	p := r.URL.Path
	switch {
	case post && p == "/checkout_sessions":
		var in struct {
			LineItems []struct {
				ID       string `json:"id"`
				Quantity int    `json:"quantity"`
			} `json:"line_items"`
		}
		if json.Unmarshal(body, &in) != nil || len(in.LineItems) == 0 {
			status, out = acpErr(400, "missing", "line_items")
			break
		}
		var want []Want
		for _, l := range in.LineItems {
			want = append(want, Want{l.ID, l.Quantity})
		}
		c, err := a.st.CreateCheckout(want)
		if err != nil {
			status, out = acpErr(422, "invalid", err.Error())
			break
		}
		status, out = 201, a.session(c)
	case strings.HasPrefix(p, "/checkout_sessions/"):
		id, action, _ := strings.Cut(strings.TrimPrefix(p, "/checkout_sessions/"), "/")
		switch {
		case r.Method == http.MethodGet && action == "":
			if c, ok := a.st.GetCheckout(id); ok {
				status, out = 200, a.session(c)
			} else {
				status, out = acpErr(404, "not_found", "checkout session")
			}
		case post && action == "":
			var in struct {
				Buyer struct {
					Email     string `json:"email"`
					FirstName string `json:"first_name"`
				} `json:"buyer"`
				FulfillmentDetails struct {
					Address struct {
						Line1 string `json:"line_one"`
					} `json:"address"`
				} `json:"fulfillment_details"`
			}
			_ = json.Unmarshal(body, &in)
			c, err := a.st.UpdateCheckout(id, in.Buyer.Email, in.Buyer.FirstName, in.FulfillmentDetails.Address.Line1)
			if err != nil {
				status, out = acpErr(404, "not_found", "checkout session")
			} else {
				status, out = 200, a.session(c)
			}
		case post && action == "complete":
			var in struct {
				PaymentData struct {
					Instrument struct {
						Credential struct {
							Token string `json:"token"`
						} `json:"credential"`
					} `json:"instrument"`
				} `json:"payment_data"`
			}
			_ = json.Unmarshal(body, &in)
			c, _, err := a.st.Complete(id, in.PaymentData.Instrument.Credential.Token)
			if err != nil {
				status, out = acpErr(422, "payment_declined", err.Error())
			} else {
				status, out = 200, a.session(c)
			}
		default:
			status, out = acpErr(404, "not_found", "path")
		}
	default:
		status, out = acpErr(404, "not_found", "path")
	}
	b, _ := json.Marshal(out)
	if post {
		a.idemMu.Lock()
		a.idem[key] = idemEntry{string(sum[:]), status, b}
		a.idemMu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	if post {
		w.Header().Set("Idempotency-Key", key)
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
