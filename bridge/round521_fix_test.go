package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// bugs 585, 586: a code as people type it
func TestCodeDigits(t *testing.T) {
	for in, want := range map[string]string{"12 34-56": "123456", "۱۲۳ ۴۵۶": "123456", "１２３４": "1234", "१२३": "123", " 12.34 ": "1234", "12a4": "12a4"} {
		if got := codeDigits(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// bugs 596, 598: one real email or phone
func TestContactArgsStrict(t *testing.T) {
	for _, bad := range []string{"a@b", "a@b.com\r\nBcc: x@y.z", "a b@c.com", "a@@b.com", "@b.com", "+++++++", "12-3", "98+9121234567", "1234567890123456"} {
		if contactArgs(bad) != nil {
			t.Errorf("%q passed", bad)
		}
	}
	for _, good := range []string{"a@b.com", "+98 912 123 4567", "0912-123-4567", "۰۹۱۲۱۲۳۴۵۶۷"} {
		if contactArgs(good) == nil {
			t.Errorf("%q refused", good)
		}
	}
}

// bugs 703, 704: a sale at or above the price is not a sale
func TestEffectiveSale(t *testing.T) {
	p := Product{Price: Money{Amount: 100, Currency: "USD"}, SalePrice: &Money{Amount: 150, Currency: "USD"}}
	if p.Effective().Amount != 100 {
		t.Fatal("higher sale used")
	}
	p.SalePrice = &Money{Amount: 80, Currency: "EUR"}
	if p.Effective().Amount != 100 {
		t.Fatal("sale in another currency used")
	}
	p.SalePrice = &Money{Amount: 80, Currency: "USD"}
	if p.Effective().Amount != 80 {
		t.Fatal("real sale ignored")
	}
}

// bug 666 and 688: a numeric id, and the order this checkout made
func TestFlexIDAndFailed(t *testing.T) {
	var o struct{ ID flexID }
	if json.Unmarshal([]byte(`{"ID":1234}`), &o) != nil || o.ID != "1234" {
		t.Fatal(o.ID)
	}
	if !failed("Cancelled") || failed("pending") || paid("failed") {
		t.Fatal("status words")
	}
}

// bugs 579, 713: another store's checkout is not found
func TestCheckoutBoundToStore(t *testing.T) {
	s := &MemorySessions{}
	a := &Bridge{Store: "https://a.example/.well-known/open-action.json", Sessions: s}
	c := &Checkout{ID: "x", Status: "incomplete", Store: a.Store, Created: a.now()}
	_ = s.Put(context.Background(), c)
	if _, err := a.Get(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	other := &Bridge{Store: "https://b.example/.well-known/open-action.json", Sessions: s}
	if _, err := other.Get(context.Background(), "x"); err != ErrNotFound {
		t.Fatal("another store's bridge read it")
	}
}

// bug 748: a cross-site form post never reaches a write; bug 719: the store's origin
func TestJSONWritesAndOrigin(t *testing.T) {
	b := &Bridge{Store: "https://user:pw@shop.example/sub/.well-known/open-action.json?x=1"}
	if got := b.storeOrigin(); got != "https://shop.example/sub/" {
		t.Fatal(got)
	}
	h := b.Handler()
	r := httptest.NewRequest(http.MethodPost, "/ucp/v1/checkout-sessions", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatal(w.Code)
	}
}

// bug 627: a form that would write over address@1's own words is not used
func TestReservedFormKeys(t *testing.T) {
	f := AddressForm{Fields: []FormField{{Key: "line"}, {Key: "city"}, {Key: "id"}}}
	if f.usable() {
		t.Fatal("id accepted as a form key")
	}
}

// bug 562: a busy store is a 503, not a 422
func TestBusyIs503(t *testing.T) {
	if statusOf(&StoreError{Code: "busy"}) != http.StatusServiceUnavailable {
		t.Fatal("busy")
	}
}

// bugs 662, 663
func TestMoneyKeepsSign(t *testing.T) {
	if got := money(-50, "USD", false); got != "-0.50 USD" {
		t.Fatal(got)
	}
}

// bugs 971, 972 are in oacrypto; here bug 977: a checkout touched lately stays
func TestStaleFromLastTouch(t *testing.T) {
	c := &Checkout{Created: time.Now().Add(-30 * time.Hour), Updated: time.Now().Add(-time.Hour)}
	if stale(c) {
		t.Fatal("an active checkout expired")
	}
	c.Created = time.Now().Add(-8 * 24 * time.Hour)
	if !stale(c) {
		t.Fatal("a week-old checkout lives")
	}
}

// bugs 831, 832: a placed order is not «canceled» by emptying the cart
func TestCancelRefusesPlacedOrder(t *testing.T) {
	s := &MemorySessions{}
	b := &Bridge{Sessions: s}
	_ = s.Put(context.Background(), &Checkout{ID: "p", Status: "complete_in_progress", Created: time.Now(), Updated: time.Now()})
	if _, err := b.Cancel(context.Background(), "p"); err == nil {
		t.Fatal("canceled a placed order")
	}
}

// bugs 1263, 1265: one country code, upper case; bug 1090: no contact in the counter
func TestCountryAndContactKey(t *testing.T) {
	b := &Bridge{Sessions: &MemorySessions{}}
	if _, err := b.apply(context.Background(), &Checkout{ID: "c"}, Input{Address: &Address{Line: "x", Country: "Iran"}}); err == nil {
		t.Fatal("Iran accepted as a code")
	}
	if k := contactKey("Buyer@Example.com"); strings.Contains(k, "example") || k != contactKey("buyer@example.com") {
		t.Fatal(k)
	}
	if contactKey("+98 912 123 4567") != contactKey("09121234567") {
		t.Fatal("one phone, two keys")
	}
}

// bug 1132: what a complete carries is applied first
func TestCompleteAppliesBody(t *testing.T) {
	w := newWorld(t, true)
	h := map[string]string{"Idempotency-Key": "cw-1"}
	for k, v := range ucpH {
		h[k] = v
	}
	st, co, _ := do(t, "POST", w.bridge.Base+"/ucp/v1/checkout-sessions", map[string]any{"line_items": []any{map[string]any{"item": map[string]any{"id": "b1"}, "quantity": 1}}}, h)
	if st != 201 {
		t.Fatalf("create: %d %v", st, co)
	}
	h["Idempotency-Key"] = "cw-2"
	body := map[string]any{"buyer": map[string]any{"email": "buyer@example.com"},
		"fulfillment": map[string]any{"methods": []any{map[string]any{"type": "shipping", "destinations": []any{map[string]any{"street_address": "1 Main St", "address_locality": "Tehran", "postal_code": "1234567890"}}}}}}
	if st, co, _ = do(t, "POST", w.bridge.Base+"/ucp/v1/checkout-sessions/"+co["id"].(string)+"/complete", body, h); st != 200 {
		t.Fatalf("complete with the buyer in it: %d %v", st, co)
	}
}

// a POST on a placed checkout whose poll is due does not wait on its own lock
func TestPagePostOnPlacedDoesNotHang(t *testing.T) {
	s := &MemorySessions{}
	b := &Bridge{Sessions: s, PollEvery: -1, Name: "S", Client: &oa.Client{}}
	_ = s.Put(context.Background(), &Checkout{ID: "h", Status: "complete_in_progress", Order: "1", Pay: "https://x/pay", Form: "f", Who: &oa.Claims{Sub: "s"}, Created: time.Now(), Updated: time.Now()})
	r := httptest.NewRequest(http.MethodPost, "/continue/h", strings.NewReader("form=f&do=place"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("id", "h")
	done := make(chan struct{})
	go func() { b.page(httptest.NewRecorder(), r); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the page hung on its own lock")
	}
}

// bug 1637: an empty line list is refused; bug 1745: a failed change keeps the cart and the checkout in step
func TestUpdateEmptyAndFailedLines(t *testing.T) {
	w := newWorld(t, true)
	h := map[string]string{"Idempotency-Key": "ul-1"}
	for k, v := range ucpH {
		h[k] = v
	}
	st, co, _ := do(t, "POST", w.bridge.Base+"/ucp/v1/checkout-sessions", map[string]any{"line_items": []any{map[string]any{"item": map[string]any{"id": "b1"}, "quantity": 1}}}, h)
	if st != 201 {
		t.Fatalf("create: %d %v", st, co)
	}
	id := co["id"].(string)
	h["Idempotency-Key"] = "ul-2"
	if st, _, _ = do(t, "PUT", w.bridge.Base+"/ucp/v1/checkout-sessions/"+id, map[string]any{"line_items": []any{}}, h); st != 422 {
		t.Fatalf("empty lines: %d", st)
	}
	before, _ := w.bridge.Get(context.Background(), id)
	total := before.Total
	if _, err := w.bridge.Update(context.Background(), id, Input{Items: []Want{{ProductID: "no-such-product", Quantity: 1}}}); err == nil {
		t.Fatal("an unknown product was added")
	}
	after, _ := w.bridge.Get(context.Background(), id)
	if len(after.Lines) != 1 || after.Total != total {
		t.Fatalf("after a failed change: %+v", after.Lines)
	}
}
