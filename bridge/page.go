package bridge

import (
	"crypto/subtle"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

// The buyer's page (continue_url): the cart, «send me the code», the code, then the store's own pay page. One
// column, big type, white ground, black ink; Persian and right-to-left when the browser asks for Persian.

type pageWords struct {
	Dir, Lang                                                string
	Title, Cart, Total, Contact, ContactHint, Address, City  string
	Postcode, Send, CodeLabel, Confirm, Again, Pay, PayHint  string
	Paid, Canceled, Gone, WrongCode, Down, TooMany, NeedAddr string
	NeedContact, Footer, Extra, Phone, NeedPhone             string
}

var wordsFa = pageWords{
	Dir: "rtl", Lang: "fa",
	Title: "تکمیل خرید از %s", Cart: "سبد شما", Total: "جمع", Contact: "ایمیل یا شماره موبایل",
	ContactHint: "فروشگاه یک کد برایتان می‌فرستد تا مطمئن شود خودتان هستید.", Address: "نشانی", City: "شهر", Postcode: "کد پستی",
	Send: "فرستادن کد", CodeLabel: "کد %s رقمی که فروشگاه به %s فرستاد", Confirm: "تایید و رفتن به پرداخت", Again: "کد نرسید؟ دوباره بفرستید",
	Pay: "رفتن به صفحه‌ی پرداخت", PayHint: "پرداخت روی صفحه‌ی خود فروشگاه انجام می‌شود.",
	Paid: "پرداخت شد. شماره‌ی سفارش %s", Canceled: "این خرید لغو شده است.", Gone: "این خرید پیدا نشد یا بیش از یک روز از آن گذشته است.",
	WrongCode: "کد درست نبود. دوباره امتحان کنید.", Down: "فروشگاه الان جواب نداد. چند لحظه بعد دوباره امتحان کنید.",
	TooMany: "برای این خرید بیش از ۳ بار کد خواسته شد. از خود فروشگاه خرید کنید.", NeedAddr: "نشانی و شهر را بنویسید.",
	NeedContact: "یک ایمیل یا شماره موبایل درست بنویسید.", Footer: "این خرید از راه پروتکل DCP به فروشگاه می‌رسد.",
	Extra: "ارسال و هزینه‌های دیگر", Phone: "شماره موبایل", NeedPhone: "یک شماره موبایل درست بنویسید؛ این فروشگاه با شماره وارد می‌کند.",
}

var wordsEn = pageWords{
	Dir: "ltr", Lang: "en",
	Title: "Finish your order from %s", Cart: "Your cart", Total: "Total", Contact: "Email or mobile number",
	ContactHint: "The store sends you a code to make sure it is you.", Address: "Address", City: "City", Postcode: "Postcode",
	Send: "Send the code", CodeLabel: "The %s-digit code the store sent to %s", Confirm: "Confirm and go to payment", Again: "No code? Send it again",
	Pay: "Go to the payment page", PayHint: "You pay on the store's own page.",
	Paid: "Paid. Order number %s", Canceled: "This order was canceled.", Gone: "This order was not found, or it is more than a day old.",
	WrongCode: "That code was not right. Try again.", Down: "The store did not answer just now. Try again in a moment.",
	TooMany: "A code was asked for more than 3 times for this order. Buy on the store's own site.", NeedAddr: "Write the address and the city.",
	NeedContact: "Write a valid email or mobile number.", Footer: "This order reaches the store over the DCP protocol.",
	Extra: "Shipping and other costs", Phone: "Mobile number", NeedPhone: "Write a valid mobile number; this store signs in by phone.",
}

type pageData struct {
	W                   pageWords
	Title               string
	Lines               []pageLine
	Extra               string // what the store added to the lines (shipping, fees), when it did
	Total               string
	Step                string // contact, code, pay, paid, canceled, gone
	Contact, Digits     string
	Address, City, Post string
	NeedAddress         bool
	ContactLabel        string
	PhoneOnly           bool
	Form, Pay, Error    string
	PaidText            string
}

type pageLine struct{ Title, Qty, Total string }

var pageTpl = template.Must(template.New("p").Parse(`<!doctype html>
<html lang="{{.W.Lang}}" dir="{{.W.Dir}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#fff;color:#000;font:18px/1.7 system-ui,-apple-system,"Segoe UI",Tahoma,sans-serif}
main{max-width:480px;margin:0 auto;padding:32px 20px 48px}h1{font-size:24px;font-weight:500;margin:0 0 24px}
table{width:100%;border-collapse:collapse;margin:0 0 8px}td{padding:10px 0;border-bottom:1.4px solid #000;vertical-align:top}
td.n{text-align:end;white-space:nowrap;padding-inline-start:12px}tr.t td{border-bottom:0;font-weight:600}
label{display:block;margin:24px 0 8px}input{width:100%;height:52px;font:inherit;padding:0 14px;border:1.4px solid #000;border-radius:2px;background:#fff;color:#000}
input:focus{outline:3px solid #2563eb;outline-offset:2px}.hint{color:#444;font-size:16px;margin:8px 0 0}
button,a.btn{display:block;width:100%;height:56px;margin:28px 0 0;font:inherit;font-weight:600;border:0;border-radius:2px;background:#000;color:#fff;text-align:center;line-height:56px;text-decoration:none;cursor:pointer}
button.link{background:none;color:#000;text-decoration:underline;height:auto;min-height:44px;line-height:1.7;margin:16px 0 0;font-weight:400}
.err{border:1.4px solid #b91c1c;color:#b91c1c;padding:12px 14px;border-radius:2px;margin:0 0 20px}footer{margin:40px 0 0;color:#444;font-size:14px}
</style></head><body><main>
<h1>{{.Title}}</h1>
{{if .Error}}<p class="err" role="alert">{{.Error}}</p>{{end}}
{{if .Lines}}<table aria-label="{{.W.Cart}}">{{range .Lines}}<tr><td>{{.Title}} × {{.Qty}}</td><td class="n">{{.Total}}</td></tr>{{end}}{{if .Extra}}<tr><td>{{.W.Extra}}</td><td class="n">{{.Extra}}</td></tr>{{end}}<tr class="t"><td>{{.W.Total}}</td><td class="n">{{.Total}}</td></tr></table>{{end}}
{{if eq .Step "contact"}}<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="send">
<label for="c">{{.ContactLabel}}</label>{{if .PhoneOnly}}<input id="c" name="contact" value="{{.Contact}}" autocomplete="tel" inputmode="tel" required dir="ltr">{{else}}<input id="c" name="contact" value="{{.Contact}}" autocomplete="email" inputmode="email" required dir="ltr">{{end}}
<p class="hint">{{.W.ContactHint}}</p>
{{if .NeedAddress}}<label for="a">{{.W.Address}}</label><input id="a" name="address" value="{{.Address}}" autocomplete="street-address" required>
<label for="ci">{{.W.City}}</label><input id="ci" name="city" value="{{.City}}" autocomplete="address-level2" required>
<label for="p">{{.W.Postcode}}</label><input id="p" name="postcode" value="{{.Post}}" autocomplete="postal-code" inputmode="numeric" dir="ltr">{{end}}
<button type="submit">{{.W.Send}}</button></form>
{{else if eq .Step "code"}}<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="verify">
<label for="k">{{.Digits}}</label><input id="k" name="code" autocomplete="one-time-code" inputmode="numeric" required dir="ltr" autofocus>
<button type="submit">{{.W.Confirm}}</button></form>
<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="send"><input type="hidden" name="contact" value="{{.Contact}}"><button class="link" type="submit">{{.W.Again}}</button></form>
{{else if eq .Step "pay"}}<p>{{.W.PayHint}}</p><a class="btn" href="{{.Pay}}" rel="noopener">{{.W.Pay}}</a>
{{else if eq .Step "paid"}}<p>{{.PaidText}}</p>
{{else if eq .Step "canceled"}}<p>{{.W.Canceled}}</p>
{{else}}<p>{{.W.Gone}}</p>{{end}}
<footer>{{.W.Footer}}</footer>
</main></body></html>`))

func (b *Bridge) page(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	// the form posts here and is answered with a redirect to the store's https pay page: form-action allows both
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' https:; base-uri 'none'; frame-ancestors 'none'")
	// ?lang=fa or ?lang=en wins (a store or an agent that knows the buyer's language), then the browser's own
	fa := strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "fa")
	switch r.URL.Query().Get("lang") {
	case "fa":
		fa = true
	case "en":
		fa = false
	}
	words := wordsEn
	if fa {
		words = wordsFa
	}
	ctx := r.Context()
	d := pageData{W: words, Title: sprintf(words.Title, b.SiteName(ctx)), ContactLabel: words.Contact, PhoneOnly: b.PhoneOnly(ctx)}
	if d.PhoneOnly {
		d.ContactLabel = words.Phone
	}
	c, err := b.Get(ctx, r.PathValue("id"))
	if err != nil {
		d.Step = "gone"
		w.WriteHeader(http.StatusNotFound)
		_ = pageTpl.Execute(w, d)
		return
	}
	if r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.PostFormValue("form")), []byte(c.Form)) != 1 {
			http.Error(w, "stale form", http.StatusForbidden)
			return
		}
		switch r.PostFormValue("do") {
		case "send":
			if a := strings.TrimSpace(r.PostFormValue("address")); a != "" {
				c.Address = Address{Line: a, City: strings.TrimSpace(r.PostFormValue("city")), Postcode: strings.TrimSpace(r.PostFormValue("postcode")), Country: c.Address.Country}
			}
			if c.Address.Line == "" || c.Address.City == "" {
				d.Error = words.NeedAddr
				break
			}
			digits, err := b.SendCode(ctx, c, r.PostFormValue("contact"))
			if err != nil {
				d.Error = pageErr(words, err, c)
				if d.PhoneOnly && errors.Is(err, ErrInvalid) && !strings.Contains(err.Error(), "too many") {
					d.Error = words.NeedPhone
				}
				break
			}
			c.Note = strconv.Itoa(digits)
			_ = b.sessions().Put(ctx, c)
		case "verify":
			pay, err := b.Finish(ctx, c, r.PostFormValue("code"))
			if err != nil {
				d.Error = pageErr(words, err, c)
				if errors.Is(err, ErrWrongCode) {
					d.Error = words.WrongCode
				}
				break
			}
			http.Redirect(w, r, pay, http.StatusSeeOther)
			return
		}
	}
	for _, l := range c.Lines {
		d.Lines = append(d.Lines, pageLine{Title: l.Title, Qty: num(int64(l.Quantity), fa), Total: money(l.Total, c.Currency, fa)})
	}
	d.Total = money(c.Total, c.Currency, fa)
	var sum int64
	for _, l := range c.Lines {
		sum += l.Total
	}
	if c.Total > sum {
		// the store's own total, after the checkout started, holds shipping and fees: the rows add up to it
		d.Extra = money(c.Total-sum, c.Currency, fa)
	}
	d.Form, d.Address, d.City, d.Post = c.Form, c.Address.Line, c.Address.City, c.Address.Postcode
	d.NeedAddress = c.Address.Line == "" || c.Address.City == ""
	d.Contact = c.Contact
	if d.Contact == "" {
		d.Contact = c.Buyer.Email
		if d.Contact == "" || d.PhoneOnly {
			d.Contact = c.Buyer.Phone
		}
	}
	switch {
	case c.Status == "completed":
		d.Step, d.PaidText = "paid", sprintf(words.Paid, c.Order)
	case c.Status == "canceled":
		d.Step = "canceled"
	case c.Status == "complete_in_progress" && c.Pay != "":
		d.Step, d.Pay = "pay", c.Pay
	case c.Contact != "" && c.Who == nil && d.Error != words.NeedAddr:
		digits := c.Note
		if digits == "" || digits == "0" {
			digits = "?"
		}
		if fa {
			digits = num64(digits)
		}
		d.Step, d.Digits = "code", sprintf(sprintf(words.CodeLabel, digits), c.Contact)
	default:
		d.Step = "contact"
	}
	_ = pageTpl.Execute(w, d)
}

func pageErr(w pageWords, err error, c *Checkout) string {
	switch {
	case c.Codes >= MaxCodes && strings.Contains(err.Error(), "too many"):
		return w.TooMany
	case errors.Is(err, ErrInvalid):
		return w.NeedContact
	default:
		return w.Down
	}
}

// sprintf fills the first %s only, so a store's name or a contact can never be read as a format.
func sprintf(f, v string) string { return strings.Replace(f, "%s", v, 1) }

var faDigits = strings.NewReplacer("0", "۰", "1", "۱", "2", "۲", "3", "۳", "4", "۴", "5", "۵", "6", "۶", "7", "۷", "8", "۸", "9", "۹")

func num64(s string) string { return faDigits.Replace(s) }

func num(n int64, fa bool) string {
	s := group(strconv.FormatInt(n, 10), ",")
	if fa {
		return faDigits.Replace(strings.ReplaceAll(s, ",", "٬"))
	}
	return s
}

func group(s, sep string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var out []string
	for len(s) > 3 {
		out = append([]string{s[len(s)-3:]}, out...)
		s = s[:len(s)-3]
	}
	out = append([]string{s}, out...)
	r := strings.Join(out, sep)
	if neg {
		return "-" + r
	}
	return r
}

// money writes an amount in the currency's smallest unit: rial and toman have none below one, euro and dollar have
// cents.
func money(amount int64, cur string, fa bool) string {
	cur = strings.ToUpper(cur)
	switch cur {
	case "IRR":
		if fa {
			return num(amount, true) + " ریال"
		}
		return num(amount, false) + " IRR"
	case "IRT":
		if fa {
			return num(amount, true) + " تومان"
		}
		return num(amount, false) + " toman"
	case "":
		return num(amount, fa)
	}
	whole, cents := amount/100, amount%100
	if cents < 0 {
		cents = -cents
	}
	s := num(whole, fa) + "." + strconv.FormatInt(100+cents, 10)[1:]
	if fa {
		s = faDigits.Replace(strings.Replace(s, ".", "٫", 1))
	}
	return s + " " + cur
}
