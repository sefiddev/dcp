package bridge

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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
	Region, Recipient, RecipientPhone, Country, Choose       string
	Missing, ChooseIt, NotRight, NotAllowed, CodeGone        string
	CodeWait, CodeLimit, Place, AddrRefused, SignedIn        string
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
	Region: "استان", Recipient: "نام گیرنده", RecipientPhone: "شماره‌ی گیرنده", Country: "کشور", Choose: "انتخاب کنید",
	Missing: "%s را بنویسید.", ChooseIt: "%s را از فهرست انتخاب کنید.", NotRight: "%s درست نیست.",
	NotAllowed: "فروشگاه اجازه نمی‌دهد این شماره از این راه خرید کند. با شماره‌ی دیگری امتحان کنید یا از سایت خود فروشگاه بخرید.",
	CodeGone:   "این کد دیگر کار نمی‌کند. یک کد تازه بخواهید.", CodeWait: "فروشگاه همین الان یک کد فرستاد. یک دقیقه صبر کنید و دوباره بخواهید.",
	CodeLimit: "امروز برای این شماره کد زیادی خواسته شد. فردا دوباره امتحان کنید.", Place: "ادامه و رفتن به پرداخت",
	AddrRefused: "فروشگاه این نشانی را نپذیرفت. نشانی را درست کنید.", SignedIn: "وارد شدید. نشانی را درست کنید تا به پرداخت بروید.",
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
	Region: "State or province", Recipient: "Recipient's name", RecipientPhone: "Recipient's phone", Country: "Country", Choose: "Choose",
	Missing: "%s is missing.", ChooseIt: "Choose %s from the list.", NotRight: "%s is not right.",
	NotAllowed: "The store does not let this number buy this way. Try another number, or buy on the store's own site.",
	CodeGone:   "This code no longer works. Ask for a new one.", CodeWait: "The store sent a code a moment ago. Wait a minute and ask again.",
	CodeLimit: "Too many codes were asked for this number today. Try again tomorrow.", Place: "Continue to payment",
	AddrRefused: "The store did not accept this address. Fix it and try again.", SignedIn: "You are signed in. Fix the address to go on to payment.",
}

type pageData struct {
	W            pageWords
	Title        string
	Lines        []pageLine
	Extra        string // what the store added to the lines (shipping, fees), when it did
	Total        string
	Step         string // contact, code, address, pay, paid, canceled, gone
	Contact      string
	Digits       string
	Fields       []pageField // the store's address form, when the address is still needed
	ContactLabel string
	PhoneOnly    bool
	Form, Pay    string
	Error, Note  string
	PaidText     string
	bad          *Problem // the field the error is about, shown under it
}

// pageField is one field of the store's address form on the page: a list to choose from, or a box to type in.
type pageField struct {
	Name, Label, Value, Auto, Mode, Dir, Hint, Choose string
	Error                                             string // what is wrong with this field; it gets the focus
	Required, Select, Parent, Child, Country          bool
	Options                                           []pageOpt
	Groups                                            []pageGroup
}

type pageOpt struct {
	Value, Label string
	Selected     bool
}

type pageGroup struct {
	Label   string
	Options []pageOpt
}

type pageLine struct{ Title, Qty, Total string }

// pageScript makes the city list follow the province (the cities come grouped under their provinces, so the page
// still works without it) and reloads the form when the country changes. Allowed by its hash alone.
const pageScript = `(function(){var p=document.querySelector("select[data-parent]"),c=document.querySelector("select[data-child]");if(p&&c){var g={},ph=c.options[0].text;[].forEach.call(c.querySelectorAll("optgroup"),function(o){g[o.label]=[].map.call(o.children,function(x){return x.value})});var f=function(){var v=c.value,l=g[p.value]||[];c.textContent="";c.add(new Option(ph,""));l.forEach(function(n){c.add(new Option(n,n))});c.value=l.indexOf(v)<0?"":v;c.disabled=!l.length};p.addEventListener("change",f);f()}var k=document.querySelector("select[data-country]");if(k)k.addEventListener("change",function(){var q=new URLSearchParams(location.search);q.set("country",k.value);location.search=q.toString()})})();`

var pageScriptHash = func() string {
	h := sha256.Sum256([]byte(pageScript))
	return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
}()

var pageTpl = template.Must(template.New("p").Parse(`{{define "fields"}}{{range .}}<label for="{{.Name}}">{{.Label}}</label>{{if .Select}}<select id="{{.Name}}" name="{{.Name}}" autocomplete="{{.Auto}}"{{if .Error}} aria-invalid="true" aria-describedby="{{.Name}}-err" autofocus{{end}}{{if .Required}} required{{end}}{{if .Parent}} data-parent{{end}}{{if .Child}} data-child{{end}}{{if .Country}} data-country{{end}}><option value="">{{.Choose}}</option>{{range .Options}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}{{range .Groups}}<optgroup label="{{.Label}}">{{range .Options}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</optgroup>{{end}}</select>{{else}}<input id="{{.Name}}" name="{{.Name}}" value="{{.Value}}" autocomplete="{{.Auto}}"{{if .Mode}} inputmode="{{.Mode}}"{{end}}{{if .Dir}} dir="{{.Dir}}"{{end}}{{if .Error}} aria-invalid="true" aria-describedby="{{.Name}}-err" autofocus{{end}}{{if .Required}} required{{end}}>{{end}}{{if .Error}}<p class="ferr" id="{{.Name}}-err" role="alert">{{.Error}}</p>{{else if .Hint}}<p class="hint">{{.Hint}}</p>{{end}}
{{end}}{{end}}<!doctype html>
<html lang="{{.W.Lang}}" dir="{{.W.Dir}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#fff;color:#000;font:18px/1.7 system-ui,-apple-system,"Segoe UI",Tahoma,sans-serif}
main{max-width:480px;margin:0 auto;padding:32px 20px 48px}h1{font-size:24px;font-weight:500;margin:0 0 24px}
table{width:100%;border-collapse:collapse;margin:0 0 8px}td{padding:10px 0;border-bottom:1.4px solid #000;vertical-align:top}
td.n{text-align:end;white-space:nowrap;padding-inline-start:12px}tr.t td{border-bottom:0;font-weight:600}
label{display:block;margin:24px 0 8px}input,select{display:block;width:100%;height:52px;font:inherit;padding:0 14px;border:1.4px solid #000;border-radius:2px;background:#fff;color:#000}
select{appearance:none;-webkit-appearance:none;background-image:linear-gradient(45deg,transparent 50%,#000 50%),linear-gradient(135deg,#000 50%,transparent 50%);background-size:6px 6px,6px 6px;background-repeat:no-repeat;background-position:right 22px center,right 16px center;padding-inline-end:40px}
[dir=rtl] select{background-position:left 16px center,left 22px center}select:disabled{color:#666;border-color:#999}
input:focus,select:focus{outline:3px solid #2563eb;outline-offset:2px}.hint{color:#444;font-size:16px;margin:8px 0 0}
button,a.btn{display:block;width:100%;height:56px;margin:28px 0 0;font:inherit;font-weight:600;border:0;border-radius:2px;background:#000;color:#fff;text-align:center;line-height:56px;text-decoration:none;cursor:pointer}
button.link{background:none;color:#000;text-decoration:underline;height:auto;min-height:44px;line-height:1.7;margin:16px 0 0;font-weight:400}
.err{border:1.4px solid #b91c1c;color:#b91c1c;padding:12px 14px;border-radius:2px;margin:0 0 20px}.ferr{color:#b91c1c;font-size:16px;margin:8px 0 0}
[aria-invalid=true]{border-color:#b91c1c}footer{margin:40px 0 0;color:#444;font-size:14px}
</style></head><body><main>
<h1>{{.Title}}</h1>
{{if .Error}}<p class="err" role="alert">{{.Error}}</p>{{end}}
{{if .Lines}}<table aria-label="{{.W.Cart}}">{{range .Lines}}<tr><td>{{.Title}} × {{.Qty}}</td><td class="n">{{.Total}}</td></tr>{{end}}{{if .Extra}}<tr><td>{{.W.Extra}}</td><td class="n">{{.Extra}}</td></tr>{{end}}<tr class="t"><td>{{.W.Total}}</td><td class="n">{{.Total}}</td></tr></table>{{end}}
{{if eq .Step "contact"}}<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="send">
<label for="c">{{.ContactLabel}}</label>{{if .PhoneOnly}}<input id="c" name="contact" value="{{.Contact}}" autocomplete="tel" inputmode="tel" required dir="ltr">{{else}}<input id="c" name="contact" value="{{.Contact}}" autocomplete="email" inputmode="email" required dir="ltr">{{end}}
<p class="hint">{{.W.ContactHint}}</p>
{{template "fields" .Fields}}<button type="submit">{{.W.Send}}</button></form>
{{else if eq .Step "code"}}<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="verify">
<label for="k">{{.Digits}}</label><input id="k" name="code" autocomplete="one-time-code" inputmode="numeric" required dir="ltr" autofocus>
<button type="submit">{{.W.Confirm}}</button></form>
<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="send"><input type="hidden" name="contact" value="{{.Contact}}"><button class="link" type="submit">{{.W.Again}}</button></form>
{{else if eq .Step "address"}}<form method="post"><input type="hidden" name="form" value="{{.Form}}"><input type="hidden" name="do" value="place">
<p>{{.W.SignedIn}}</p>
{{template "fields" .Fields}}<button type="submit">{{.W.Place}}</button></form>
{{else if eq .Step "pay"}}<p>{{.W.PayHint}}</p><a class="btn" href="{{.Pay}}" rel="noopener">{{.W.Pay}}</a>
{{else if eq .Step "paid"}}<p>{{.PaidText}}</p>
{{else if eq .Step "canceled"}}<p>{{.W.Canceled}}</p>
{{else}}<p>{{.W.Gone}}</p>{{end}}
<footer>{{.W.Footer}}</footer>
</main>{{if .Fields}}<script>` + pageScript + `</script>{{end}}</body></html>`))

func (b *Bridge) page(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	// the form posts here and is answered with a redirect to the store's https pay page: form-action allows both;
	// the one script is allowed by its hash
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src "+pageScriptHash+"; form-action 'self' https:; base-uri 'none'; frame-ancestors 'none'")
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
	// the store's form for the country the buyer picked (?country=), else the address's, else the store's first
	country := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country")))
	if len(country) != 2 {
		country = c.Address.Country
	}
	form := b.Form(ctx, country)
	if country != "" && form.Country != "" && !strings.EqualFold(form.Country, c.Address.Country) {
		c.Address.Country, c.Address.Region, c.Address.City = form.Country, "", ""
	}
	_, problem := form.Fit(c.Address)
	if r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.PostFormValue("form")), []byte(c.Form)) != 1 {
			http.Error(w, "stale form", http.StatusForbidden)
			return
		}
		// the address fields, when the form showed them
		posted := false
		for _, fd := range formFields(form) {
			if v, ok := r.PostForm["f_"+fd.Key]; ok {
				posted = true
				c.Address.set(fd.Key, strings.TrimSpace(firstOf(v)))
			}
		}
		if posted {
			var a Address
			a, problem = form.Fit(c.Address)
			if problem == nil {
				c.Address = a
			}
			_ = b.sessions().Put(ctx, c)
		}
		switch r.PostFormValue("do") {
		case "send":
			if problem != nil {
				d.bad = problem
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
			if err := b.Verify(ctx, c, r.PostFormValue("code")); err != nil {
				d.Error = pageErr(words, err, c)
				if errors.Is(err, ErrNotAllowed) {
					// the code is spent and this number cannot buy here: back to the number, for another one
					c.Contact, c.Note = "", ""
					_ = b.sessions().Put(ctx, c)
				}
				break
			}
			fallthrough
		case "place":
			pay, err := b.Place(ctx, c)
			if err != nil {
				var ae *AddressError
				switch {
				case errors.As(err, &ae) && ae.Store == nil:
					d.bad = &ae.Problem
				case errors.As(err, &ae):
					// the store's own «no» to the address, under its field when it names one
					d.Error = placeErr(words, err)
					if fd, ok := storeField(form, ae.Store); ok {
						d.bad, d.Error = &Problem{Field: fd, Kind: "store", Text: d.Error}, ""
					}
				default:
					d.Error = placeErr(words, err)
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
	d.Form = c.Form
	d.Contact = c.Contact
	if d.Contact == "" {
		d.Contact = c.Buyer.Email
		if d.Contact == "" || d.PhoneOnly {
			d.Contact = c.Buyer.Phone
		}
	}
	if typed := strings.TrimSpace(r.PostFormValue("contact")); typed != "" && c.Contact == "" {
		d.Contact = typed // what the buyer typed stays in the box when something else needs fixing
	}
	if d.bad != nil {
		problem = d.bad
	}
	switch {
	case c.Status == "completed":
		d.Step, d.PaidText = "paid", sprintf(words.Paid, c.Order)
	case c.Status == "canceled":
		d.Step = "canceled"
	case c.Status == "complete_in_progress" && c.Pay != "":
		d.Step, d.Pay = "pay", c.Pay
	case c.Who != nil:
		d.Step = "address"
	case c.Contact != "" && problem == nil:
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
	if (d.Step == "contact" && problem != nil) || d.Step == "address" {
		d.Fields = pageFields(form, c.Address, words)
		if d.bad != nil {
			for i := range d.Fields {
				if d.Fields[i].Name == "f_"+d.bad.Field.Key {
					d.Fields[i].Error = problemText(words, *d.bad)
				}
			}
		}
	}
	_ = pageTpl.Execute(w, d)
}

// formFields is the form's fields with the country first when the store ships to more than one.
func formFields(f AddressForm) []FormField {
	if len(f.Countries) > 1 {
		return append([]FormField{{Key: "country", Required: true, Choose: true}}, f.Fields...)
	}
	return f.Fields
}

// pageFields lays out the store's form: its labels, its lists (the city list grouped under the provinces), the
// address as far as it is known.
func pageFields(f AddressForm, a Address, w pageWords) []pageField {
	var out []pageField
	if len(f.Countries) > 1 {
		pf := pageField{Name: "f_country", Label: w.Country, Auto: "country", Select: true, Required: true, Country: true, Choose: w.Choose}
		for _, c := range f.Countries {
			pf.Options = append(pf.Options, pageOpt{Value: c.Code, Label: c.Name, Selected: strings.EqualFold(c.Code, f.Country)})
		}
		out = append(out, pf)
	}
	level, chooses := f.Places, 0
	for _, fd := range f.Fields {
		v := a.get(fd.Key)
		pf := pageField{Name: "f_" + fd.Key, Label: fieldLabel(fd, w), Value: v, Required: fd.Required, Hint: fd.Hint, Choose: w.Choose}
		pf.Auto, pf.Mode, pf.Dir = fieldInput(fd.Key)
		switch {
		case fd.Choose && chooses == 0 && len(level) > 0:
			pf.Select, pf.Parent = true, true
			for _, p := range level {
				pf.Options = append(pf.Options, pageOpt{Value: p.Name, Label: p.Name, Selected: fold(p.Name) == fold(v)})
			}
			chooses++
			if allHaveKids(level) {
				level = flatten(level) // the next list: every region's places, grouped
			} else {
				level = nil
			}
		case fd.Choose && chooses == 1 && len(level) > 0:
			pf.Select, pf.Child = true, true
			region := a.Region
			for _, g := range f.Places {
				pg := pageGroup{Label: g.Name}
				for _, p := range g.Places {
					pg.Options = append(pg.Options, pageOpt{Value: p.Name, Label: p.Name, Selected: fold(g.Name) == fold(region) && fold(p.Name) == fold(v)})
				}
				pf.Groups = append(pf.Groups, pg)
			}
			chooses++
			level = nil
		}
		out = append(out, pf)
	}
	return out
}

func allHaveKids(ps []Place) bool {
	for _, p := range ps {
		if len(p.Places) == 0 {
			return false
		}
	}
	return len(ps) > 0
}

func flatten(ps []Place) []Place {
	var out []Place
	for _, p := range ps {
		out = append(out, p.Places...)
	}
	return out
}

// fieldLabel is the store's label, else the page's own word for the key.
func fieldLabel(fd FormField, w pageWords) string {
	if fd.Label != "" {
		return fd.Label
	}
	switch fd.Key {
	case "region":
		return w.Region
	case "city":
		return w.City
	case "line":
		return w.Address
	case "postcode":
		return w.Postcode
	case "recipient":
		return w.Recipient
	case "phone":
		return w.RecipientPhone
	case "country":
		return w.Country
	}
	return fd.Key
}

// fieldInput is the browser's autofill name, keyboard and direction for a key.
func fieldInput(key string) (auto, mode, dir string) {
	switch key {
	case "region":
		return "address-level1", "", ""
	case "city":
		return "address-level2", "", ""
	case "line":
		return "street-address", "", ""
	case "postcode":
		return "postal-code", "numeric", "ltr"
	case "recipient":
		return "name", "", ""
	case "phone":
		return "tel", "tel", "ltr"
	}
	return "off", "", ""
}

func problemText(w pageWords, p Problem) string {
	label := fieldLabel(p.Field, w)
	var s string
	switch {
	case p.Kind == "choose" || (p.Kind == "missing" && p.Field.Choose):
		s = sprintf(w.ChooseIt, label)
	case p.Kind == "store":
		s = p.Text
	case p.Kind == "pattern":
		s = sprintf(w.NotRight, label)
		if p.Field.Hint != "" {
			s = strings.TrimSuffix(s, ".") + " (" + p.Field.Hint + ")."
		}
	default:
		s = sprintf(w.Missing, label)
	}
	return s
}

func placeErr(w pageWords, err error) string {
	var ae *AddressError
	if errors.As(err, &ae) {
		if ae.Store == nil {
			return problemText(w, ae.Problem)
		}
		if ae.Store.Text != "" && ae.Store.Text != ae.Store.Store {
			return ae.Store.Text // the store's own words about the address
		}
		return w.AddrRefused
	}
	return w.Down
}

// storeField is the form field a store's «no» to an address is about: its reason's field, or the key in its own
// error (city_required, unknown_city, postcode_required).
func storeField(f AddressForm, se *StoreError) (FormField, bool) {
	key := se.Field
	if key == "" {
		k := se.Store
		k = strings.TrimSuffix(strings.TrimPrefix(k, "unknown_"), "_required")
		key = k
	}
	if key == "address" {
		key = "line"
	}
	for _, fd := range f.Fields {
		if fd.Key == key {
			return fd, true
		}
	}
	return FormField{}, false
}

func firstOf(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func pageErr(w pageWords, err error, c *Checkout) string {
	switch {
	case errors.Is(err, ErrNotAllowed):
		return w.NotAllowed
	case errors.Is(err, ErrCodeGone):
		return w.CodeGone
	case errors.Is(err, ErrWrongCode):
		return w.WrongCode
	case errors.Is(err, ErrCodeWait):
		return w.CodeWait
	case errors.Is(err, ErrCodeLimit):
		return w.CodeLimit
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
