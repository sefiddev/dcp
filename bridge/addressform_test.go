package bridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

var irForm = AddressForm{
	Country: "IR",
	Fields: []FormField{
		{Key: "region", Label: "استان", Required: true, Choose: true},
		{Key: "city", Label: "شهر", Required: true, Choose: true},
		{Key: "line", Label: "نشانی", Required: true},
		{Key: "postcode", Label: "کد پستی", Required: true, Pattern: "[0-9]{10}", Hint: "۱۰ رقم"},
		{Key: "recipient", Label: "نام گیرنده", Required: true},
	},
	Places: []Place{
		{Name: "تهران", ID: "THR", Places: []Place{{Name: "تهران"}, {Name: "شهریار"}}},
		{Name: "اصفهان", ID: "ESF", Places: []Place{{Name: "اصفهان"}, {Name: "کاشان"}}},
	},
}

func TestFit(t *testing.T) {
	full := Address{Region: "تهران", City: "شهریار", Line: "خیابان یک", Postcode: "۱۲۳۴۵۶۷۸۹۰", Recipient: "سام"}
	a, p := irForm.Fit(full)
	if p != nil || a.Postcode != "1234567890" || a.Country != "IR" {
		t.Fatalf("a full address: %+v %+v", a, p)
	}
	if s := irForm.sendable(a); s["region"] != "THR" || s["city"] != "شهریار" || s["line"] != "خیابان یک" {
		t.Fatalf("sendable: %v", s)
	}
	// typed by an agent: Arabic «ي», a zero-width non-joiner, spaces; the region found from the city
	x := full
	x.Region, x.City = "", " كاشان "
	if a, p = irForm.Fit(x); p != nil || a.Region != "اصفهان" || a.City != "کاشان" {
		t.Fatalf("region from the city: %+v %+v", a, p)
	}
	x = full
	x.City = "کاشان" // not under Tehran
	if _, p = irForm.Fit(x); p == nil || p.Field.Key != "city" || p.Kind != "choose" {
		t.Fatalf("a city under another province: %+v", p)
	}
	x = full
	x.Postcode = "123"
	if _, p = irForm.Fit(x); p == nil || p.Field.Key != "postcode" || p.Kind != "pattern" {
		t.Fatalf("a short postcode: %+v", p)
	}
	x = full
	x.Recipient = ""
	if _, p = irForm.Fit(x); p == nil || p.Field.Key != "recipient" || p.Kind != "missing" {
		t.Fatalf("no recipient: %+v", p)
	}
	// the plain form of a store with none: a line and a city
	if _, p = defaultForm.Fit(Address{Line: "1 Main St", City: "Tehran"}); p != nil {
		t.Fatalf("the default form: %+v", p)
	}
	if _, p = defaultForm.Fit(Address{Line: "1 Main St"}); p == nil || p.Field.Key != "city" {
		t.Fatalf("the default form, no city: %+v", p)
	}
}

// A store that publishes its address form and names its «no» to a code, the way Ketab-e Jam answers since
// 2026-12-12. Before: every refusal of signin.verify read «کد درست نبود» (Soroush's real test: his number is the
// shop's team account, refused after a right code, then «expired» on the next try), and the city was a typed box.
func TestStoreFormAndReasons(t *testing.T) {
	var mu sync.Mutex
	carts := map[string][]map[string]any{}
	var gotAddr map[string]any
	addRefused := false
	who := func(c *oa.Call) string {
		if c.Identity != nil {
			return c.Identity.Phone
		}
		return c.Guest
	}
	cart := func(k string) map[string]any {
		var total int64
		lines := []any{}
		for _, l := range carts[k] {
			lines = append(lines, l)
			total += l["total"].(int64)
		}
		return map[string]any{"lines": lines, "total": total, "currency": "IRT"}
	}
	args := func(c *oa.Call) map[string]any { m := map[string]any{}; _ = json.Unmarshal(c.Args, &m); return m }
	done := func(v any) (*oa.CallResult, error) { return oa.Answer(oa.Done("", v)), nil }
	// Ketab-e Jam's refusal: status refused, its own key and words in the data
	no := func(key, text string) (*oa.CallResult, error) {
		e := oa.Refused("refused", text)
		e.Data, _ = json.Marshal(map[string]any{"error": key, "message": text})
		return oa.Answer(e), nil
	}
	tool := func(name string, h func(*oa.Call) (*oa.CallResult, error)) oa.Tool {
		return oa.Tool{Def: oa.ToolDef{Name: name}, Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
			mu.Lock()
			defer mu.Unlock()
			return h(c)
		}}
	}
	formData, _ := json.Marshal(irForm)
	tools := []oa.Tool{
		tool("cart.get", func(c *oa.Call) (*oa.CallResult, error) { return done(cart(who(c))) }),
		tool("cart.clear", func(c *oa.Call) (*oa.CallResult, error) { carts[who(c)] = nil; return done(cart(who(c))) }),
		tool("cart.add", func(c *oa.Call) (*oa.CallResult, error) {
			a := args(c)
			carts[who(c)] = append(carts[who(c)], map[string]any{"lineId": "l1", "productId": a["productId"], "name": "حافظ", "quantity": int64(1), "price": int64(500000), "total": int64(500000)})
			return done(cart(who(c)))
		}),
		tool("cart.merge", func(c *oa.Call) (*oa.CallResult, error) {
			g := args(c)["guest"].(string)
			carts[who(c)] = append(carts[who(c)], carts[g]...)
			carts[g] = nil
			return done(cart(who(c)))
		}),
		tool("addresses.form", func(*oa.Call) (*oa.CallResult, error) {
			var m map[string]any
			_ = json.Unmarshal(formData, &m)
			return done(m)
		}),
		tool("signin.start", func(c *oa.Call) (*oa.CallResult, error) { return done(map[string]any{"ok": true, "digits": 4}) }),
		tool("signin.verify", func(c *oa.Call) (*oa.CallResult, error) {
			a := args(c)
			switch {
			case a["phone"] == "09120000001":
				return no("not_allowed", "")
			case a["code"] == "1111":
				return no("expired_code", "کد منقضی شده است؛ دوباره درخواست بده.")
			case a["code"] != "4321":
				return no("bad_code", "کد واردشده درست نیست.")
			}
			return done(map[string]any{"ok": true, "identity": map[string]any{"phone": a["phone"], "externalId": "u1"}})
		}),
		tool("addresses.add", func(c *oa.Call) (*oa.CallResult, error) {
			gotAddr = args(c)
			if !addRefused {
				addRefused = true
				return done(map[string]any{"ok": false, "error": "unknown_city", "message": "این شهر را نمی‌فرستیم."})
			}
			f := gotAddr["fields"].(map[string]any)
			return done(map[string]any{"addresses": []any{map[string]any{"id": "ad1", "address": f["address"]}}})
		}),
		tool("checkout.start", func(*oa.Call) (*oa.CallResult, error) {
			return done(map[string]any{"orderId": "7", "total": 530000, "currency": "IRT", "payUrl": "https://shop.example/pay/7"})
		}),
	}
	bizID, _ := oacrypto.NewIdentity(true)
	kem, _ := oacrypto.NewKEMKey(true)
	agentID, _ := oacrypto.NewIdentity(true)
	mux := http.NewServeMux()
	store := httptest.NewServer(mux)
	defer store.Close()
	agentURL := store.URL + "/agent.json"
	srv := &oa.Server{Doc: oa.Document{Name: "Ketab", Endpoint: store.URL + "/oa", Profiles: []string{SefidStore}}, Host: store.Listener.Addr().String(), Identity: bizID,
		KEMs: map[string]*oacrypto.KEMKey{"k": kem}, SignKID: "s", Agents: oa.StaticAgents{agentURL: {Sign: agentID.Public(), PQ: "required", Hybrid: true}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Tools: tools}
	mux.Handle("/oa", srv)
	mux.HandleFunc(oa.WellKnown, srv.ServeDiscovery)
	pub := http.NewServeMux()
	front := httptest.NewServer(pub)
	defer front.Close()
	b := &Bridge{Client: &oa.Client{Identity: agentID, AgentURL: agentURL, PQ: "required", Pins: &oa.MemoryPins{}, HTTP: store.Client()}, Store: store.URL + oa.WellKnown, Base: front.URL + "/b"}
	pub.Handle("/b/", http.StripPrefix("/b", b.Handler()))
	ctx := context.Background()

	if f := b.Form(ctx, ""); f.Country != "IR" || len(f.Places) != 2 || f.Places[0].ID != "THR" {
		t.Fatalf("the store's form: %+v", f)
	}
	// an agent's address with the city typed its own way: kept with the store's names
	c, err := b.Create(ctx, Input{Items: []Want{{"bk1", 1}}, Buyer: &Buyer{Phone: "09120000000"}, Address: &Address{Line: "خیابان یک", City: "شهريار"}})
	if err != nil || c.Address.City != "شهریار" || c.Address.Region != "تهران" {
		t.Fatalf("create: %+v %v", c, err)
	}

	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	page := b.ContinueURL(c.ID) + "?lang=fa"
	send := func(method string, form url.Values) (*http.Response, string) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		q, _ := http.NewRequest(method, page, body)
		if form != nil {
			q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := hc.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp, string(out)
	}
	resp, html := send("GET", nil)
	// the province and city as the store's lists, cities grouped under provinces, the script allowed by its hash
	for _, want := range []string{`<select id="f_region" name="f_region" autocomplete="address-level1" required data-parent>`, `<option value="تهران" selected>تهران</option>`,
		`<select id="f_city" name="f_city" autocomplete="address-level2" required data-child>`, `<optgroup label="اصفهان"><option value="اصفهان">اصفهان</option><option value="کاشان">کاشان</option></optgroup>`,
		`<option value="شهریار" selected>شهریار</option>`, `<label for="f_recipient">نام گیرنده</label>`, "<script>(function(){"} {
		if !strings.Contains(html, want) {
			t.Fatalf("first page lacks %s:\n%s", want, html)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src "+pageScriptHash+";") {
		t.Fatalf("csp: %s", csp)
	}
	tok := formRe.FindStringSubmatch(html)[1]
	fields := func(region, city, post string) url.Values {
		return url.Values{"form": {tok}, "do": {"send"}, "contact": {"09120000000"}, "f_region": {region}, "f_city": {city}, "f_line": {"خیابان یک"}, "f_postcode": {post}, "f_recipient": {"سام"}}
	}
	if _, html = send("POST", fields("تهران", "کاشان", "1234567890")); !strings.Contains(html, "شهر را از فهرست انتخاب کنید.") {
		t.Fatalf("a city of another province:\n%s", html)
	}
	// the error under its own field, which gets the focus; the phone the buyer typed stays in its box
	if _, html = send("POST", fields("تهران", "تهران", "۱۲۳")); !strings.Contains(html, `aria-invalid="true" aria-describedby="f_postcode-err" autofocus`) ||
		!strings.Contains(html, `<p class="ferr" id="f_postcode-err" role="alert">کد پستی درست نیست (۱۰ رقم).</p>`) || !strings.Contains(html, `name="contact" value="09120000000"`) || strings.Contains(html, `class="err"`) {
		t.Fatalf("a short postcode:\n%s", html)
	}
	if _, html = send("POST", fields("تهران", "تهران", "۱۲۳۴۵۶۷۸۹۰")); !strings.Contains(html, "کد ۴ رقمی که فروشگاه به 09120000000 فرستاد") {
		t.Fatalf("code step:\n%s", html)
	}
	if _, html = send("POST", url.Values{"form": {tok}, "do": {"verify"}, "code": {"1111"}}); !strings.Contains(html, "این کد دیگر کار نمی‌کند. یک کد تازه بخواهید.") {
		t.Fatalf("an expired code:\n%s", html)
	}
	if _, html = send("POST", url.Values{"form": {tok}, "do": {"verify"}, "code": {"9999"}}); !strings.Contains(html, "کد درست نبود.") {
		t.Fatalf("a wrong code:\n%s", html)
	}
	// the right code (Persian digits), and the store refuses the address: still signed in, the form again
	if _, html = send("POST", url.Values{"form": {tok}, "do": {"verify"}, "code": {"۴۳۲۱"}}); !strings.Contains(html, `id="f_city-err" role="alert">این شهر را نمی‌فرستیم.</p>`) || !strings.Contains(html, `value="place"`) || !strings.Contains(html, "وارد شدید.") {
		t.Fatalf("an address refused after the code:\n%s", html)
	}
	if f := gotAddr["fields"].(map[string]any); f["region"] != "THR" || f["city"] != "تهران" || f["postcode"] != "1234567890" || f["recipient"] != "سام" {
		t.Fatalf("address sent: %v", gotAddr)
	}
	resp, _ = send("POST", url.Values{"form": {tok}, "do": {"place"}, "f_region": {"اصفهان"}, "f_city": {"کاشان"}, "f_line": {"خیابان دو"}, "f_postcode": {"1234567890"}, "f_recipient": {"سام"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "https://shop.example/pay/7" {
		t.Fatalf("pay redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if f := gotAddr["fields"].(map[string]any); f["region"] != "ESF" || f["city"] != "کاشان" || f["address"] != "خیابان دو" {
		t.Fatalf("second address sent: %v", gotAddr)
	}

	// a team account: the store says not_allowed, the page says so and asks for another number
	c2, _ := b.Create(ctx, Input{Items: []Want{{"bk1", 1}}, Address: &Address{Line: "خیابان یک", City: "تهران", Postcode: "1234567890", Recipient: "سام"}})
	if _, err := b.SendCode(ctx, c2, "09120000001"); err != nil {
		t.Fatal(err)
	}
	page = b.ContinueURL(c2.ID) + "?lang=fa"
	_, html = send("GET", nil)
	tok = formRe.FindStringSubmatch(html)[1]
	if _, html = send("POST", url.Values{"form": {tok}, "do": {"verify"}, "code": {"4321"}}); !strings.Contains(html, "فروشگاه اجازه نمی‌دهد این شماره از این راه خرید کند.") || !strings.Contains(html, `value="send"`) {
		t.Fatalf("a team account:\n%s", html)
	}
	if err := b.Verify(ctx, c2, "4321"); err == nil {
		t.Fatal("verify with no contact")
	}
}
