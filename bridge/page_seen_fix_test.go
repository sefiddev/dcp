package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var seenRe = regexp.MustCompile(`name="seen" value="([0-9a-f]+)"`)

// bug 107: a code typed on a page that showed one cart does not place a cart the agent changed since;
// bug 106: the address is on the page before any code
func TestConfirmIsForWhatWasShown(t *testing.T) {
	w := newWorld(t, true)
	h := map[string]string{"Idempotency-Key": "seen-1"}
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
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(method string, form url.Values) (int, string) {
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
		return resp.StatusCode, string(b)
	}
	_, html := send("GET", nil)
	if !strings.Contains(html, "1 Main St") {
		t.Fatal("the address is not on the page before the code")
	}
	tok, seen := formRe.FindStringSubmatch(html)[1], seenRe.FindStringSubmatch(html)[1]
	_, html = send("POST", url.Values{"form": {tok}, "seen": {seen}, "do": {"send"}, "contact": {"buyer@example.com"}})
	seen = seenRe.FindStringSubmatch(html)[1]
	if _, err := w.bridge.Update(context.Background(), id, Input{Items: []Want{{ProductID: "b2", Quantity: 3}}}); err != nil {
		t.Fatal(err)
	}
	st, html = send("POST", url.Values{"form": {tok}, "seen": {seen}, "do": {"verify"}, "code": {"1234"}})
	if st == http.StatusSeeOther || !strings.Contains(html, "changed just now") {
		t.Fatalf("a changed cart went on: %d", st)
	}
	seen = seenRe.FindStringSubmatch(html)[1]
	if st, _ = send("POST", url.Values{"form": {tok}, "seen": {seen}, "do": {"verify"}, "code": {"1234"}}); st != http.StatusSeeOther {
		t.Fatalf("the cart seen now: %d", st)
	}
}
