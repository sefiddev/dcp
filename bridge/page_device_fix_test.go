package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

// bug 1231: someone else holding the continue link cannot place the buyer's order, or read it, after the sign-in
func TestPageBelongsToTheCodeBrowser(t *testing.T) {
	w := newWorld(t, true)
	h := map[string]string{"Idempotency-Key": "dev-1"}
	for k, v := range ucpH {
		h[k] = v
	}
	body := map[string]any{"line_items": []any{map[string]any{"item": map[string]any{"id": "b1"}, "quantity": 1}},
		"buyer":       map[string]any{"email": "buyer@example.com", "first_name": "Sam"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"type": "shipping", "destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran", "postal_code": "1234567890"}}}}}}
	st, co, _ := do(t, "POST", w.bridge.Base+"/ucp/v1/checkout-sessions", body, h)
	if st != 201 {
		t.Fatalf("create: %d %v", st, co)
	}
	id, page := co["id"].(string), co["continue_url"].(string)
	browser := func() func(string, url.Values) (int, string, string) {
		jar, _ := cookiejar.New(nil)
		hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		return func(method string, form url.Values) (int, string, string) {
			var r io.Reader
			if form != nil {
				r = strings.NewReader(form.Encode())
			}
			q, _ := http.NewRequest(method, page, r)
			q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			q.Header.Set("Accept-Language", "en")
			resp, err := hc.Do(q)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, resp.Header.Get("Location"), string(b)
		}
	}
	buyer, other := browser(), browser()
	_, _, html := buyer("GET", nil)
	tok, seen := formRe.FindStringSubmatch(html)[1], seenRe.FindStringSubmatch(html)[1]
	buyer("POST", url.Values{"form": {tok}, "seen": {seen}, "do": {"send"}, "contact": {"buyer@example.com"}})
	if _, _, html = other("POST", url.Values{"form": {tok}, "do": {"verify"}, "code": {"1234"}}); !strings.Contains(html, "another device") {
		t.Fatal("another browser checked the buyer's code")
	}
	c, _ := w.bridge.Get(context.Background(), id)
	if err := w.bridge.Verify(context.Background(), c, "1234"); err != nil {
		t.Fatal(err)
	}
	st, loc, _ := other("POST", url.Values{"form": {tok}, "do": {"place"}, "f_line": {"9 Thief Rd"}, "f_city": {"Tehran"}, "f_postcode": {"1234567890"}})
	if st != http.StatusSeeOther || strings.HasPrefix(loc, "https://") {
		t.Fatalf("another browser placed: %d %s", st, loc)
	}
	if _, _, html = other("GET", nil); !strings.Contains(html, "another device") || strings.Contains(html, "1 Main St") {
		t.Fatal("another browser sees the signed-in checkout")
	}
	if c, _ = w.bridge.Get(context.Background(), id); c.Address.Line != "1 Main St" {
		t.Fatal("the address changed: " + c.Address.Line)
	}
}
