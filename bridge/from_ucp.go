package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// UCP reads a store that speaks UCP, over whichever road its profile offers: REST, or MCP, which is the only one every
// Shopify store has (seen on 2026-12-27 at Allbirds and Kith: 2026-08-25, tools/call without a session, our own agent
// profile asked for in every call). The versions 2026-01-23 to 2026-08-25 are read alike: what differs between them is
// optional here.
type UCP struct {
	Profile string // the store's own profile, https://shop/.well-known/ucp
	// Agent is the address of our agent profile, which the store fetches: without one it answers nothing. A store answers in
	// the version the profile names, so there is one for each: «{version}» in it becomes the store's own.
	Agent string
	// Country and Currency are where the store sells: prices depend on them, and a store that is not told guesses from the
	// address of the machine that asks
	Country, Currency string
	HTTP              *http.Client
	Now               func() time.Time

	mu    sync.Mutex
	doors ucpDoors
	fixed *ucpDoors // the doors of a store without a profile
	at    time.Time
	err   error
}

type ucpDoors struct {
	name, rest, mcp string
	version         string
	search, lookup  bool
	checkout, cart  bool
	shopify         bool // its ids are gid://shopify/Product/7199: the number alone travels outward
}

// UCPAt reads a store whose MCP server has UCP's own tools though the site has no UCP profile.
func UCPAt(server, agent string, hc *http.Client) *UCP {
	return &UCP{Profile: server, Agent: agent, HTTP: hc, fixed: &ucpDoors{mcp: server, search: true, lookup: true, checkout: true, cart: true, shopify: strings.HasSuffix(hostOf(server), ".myshopify.com")}}
}

// Speaks says which language the store speaks.
func (u *UCP) Speaks() string { return "ucp" }

func (u *UCP) from() from { return from{hc: u.HTTP} }

func (u *UCP) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

// ask is the store's profile, read once an hour (a minute after a failure).
func (u *UCP) ask(ctx context.Context) (ucpDoors, error) {
	if u.fixed != nil {
		return *u.fixed, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	keep := time.Hour
	if u.err != nil {
		keep = time.Minute
	}
	if !u.at.IsZero() && u.now().Sub(u.at) < keep {
		return u.doors, u.err
	}
	body, _, err := u.from().get(ctx, u.Profile, nil)
	var d ucpDoors
	if err == nil {
		d, err = readProfile(body)
	}
	if err != nil && ctx.Err() != nil {
		return d, err // the caller left: nothing is learned of the store
	}
	u.doors, u.err, u.at = d, err, u.now()
	return d, err
}

// readProfile reads a UCP business profile. The services are a list of transports since 2026-01-23; the first draft had
// an object with one key for each.
func readProfile(body []byte) (ucpDoors, error) {
	var p struct {
		Name string `json:"name"`
		UCP  struct {
			Version      string                     `json:"version"`
			Services     map[string]json.RawMessage `json:"services"`
			Capabilities json.RawMessage            `json:"capabilities"`
		} `json:"ucp"`
		Business struct {
			Name string `json:"name"`
		} `json:"business"`
	}
	var d ucpDoors
	if json.Unmarshal(body, &p) != nil || p.UCP.Version == "" {
		return d, fmt.Errorf("%w: not a UCP profile", ErrUnavailable)
	}
	d.name, d.version = cmp.Or(p.Name, p.Business.Name), p.UCP.Version
	raw := p.UCP.Services["dev.ucp.shopping"]
	type door struct {
		Transport string `json:"transport"`
		Endpoint  string `json:"endpoint"`
	}
	var list []door
	if json.Unmarshal(raw, &list) != nil {
		var old struct {
			REST door `json:"rest"`
			MCP  door `json:"mcp"`
		}
		_ = json.Unmarshal(raw, &old)
		list = []door{{"rest", old.REST.Endpoint}, {"mcp", old.MCP.Endpoint}}
	}
	for _, x := range list {
		if x.Transport == "rest" && d.rest == "" && x.Endpoint != "" {
			d.rest = strings.TrimRight(x.Endpoint, "/")
		}
		if x.Transport == "mcp" && d.mcp == "" {
			d.mcp = x.Endpoint
		}
	}
	if d.rest == "" && d.mcp == "" {
		return d, fmt.Errorf("%w: its UCP profile names no REST or MCP address", ErrUnavailable)
	}
	// capabilities by name (2026-04-08 on), or a list of {name}
	var names []string
	var byName map[string]json.RawMessage
	if json.Unmarshal(p.UCP.Capabilities, &byName) == nil {
		for k := range byName {
			names = append(names, k)
		}
	} else {
		var l []struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(p.UCP.Capabilities, &l)
		for _, x := range l {
			names = append(names, x.Name)
		}
	}
	for _, n := range names {
		switch {
		case n == "dev.ucp.shopping.catalog.search", n == "dev.ucp.shopping.catalog":
			d.search = true
			d.lookup = d.lookup || n == "dev.ucp.shopping.catalog"
		case n == "dev.ucp.shopping.catalog.lookup":
			d.lookup = true
		case n == "dev.ucp.shopping.checkout":
			d.checkout = true
		case n == "dev.ucp.shopping.cart":
			d.cart = true
		case strings.HasPrefix(n, "dev.shopify."):
			d.shopify = true
		}
	}
	return d, nil
}

// Name is the store's own name, when its profile gives one.
func (u *UCP) Name(ctx context.Context) string {
	d, _ := u.ask(ctx)
	return cmp.Or(d.name, strings.TrimPrefix(hostOf(u.Profile), "www."))
}

// call asks one thing of the store: the MCP tool or the REST road, whichever the store has. REST is taken first: it is
// one step shorter.
func (u *UCP) call(ctx context.Context, d ucpDoors, method, path, tool string, args map[string]any) (json.RawMessage, error) {
	if d.rest != "" {
		var body any
		for _, k := range []string{"catalog", "checkout", "cart"} {
			if v, has := args[k]; has {
				body = v
			}
		}
		h := http.Header{"Request-Id": {newID()}, "Ucp-Agent": {`profile="` + u.agent(d) + `"`}}
		if method != http.MethodGet {
			h.Set("Idempotency-Key", newID())
			if body == nil {
				body = map[string]any{}
			}
		}
		out, _, err := u.from().send(ctx, method, d.rest+path, body, h)
		var no *httpNo
		if errors.As(err, &no) {
			return nil, refusal(no)
		}
		if err != nil {
			return nil, err
		}
		if e := ucpError(out); e != nil {
			return nil, notFound(e)
		}
		return out, nil
	}
	args["meta"] = map[string]any{"ucp-agent": map[string]any{"profile": u.agent(d)}, "idempotency-key": newID()}
	out, err := u.from().tool(ctx, d.mcp, tool, args)
	var se *StoreError
	if errors.As(err, &se) {
		return nil, notFound(se)
	}
	if err != nil {
		return nil, err
	}
	if e := ucpError(out); e != nil {
		return nil, notFound(e)
	}
	return out, nil
}

func (u *UCP) agent(d ucpDoors) string {
	return strings.ReplaceAll(u.Agent, "{version}", cmp.Or(d.version, UCPVersion))
}

// where is what the store is told of the buyer's market, or nothing.
func (u *UCP) where() map[string]any {
	c := map[string]any{}
	if u.Country != "" {
		c["address_country"] = u.Country
	}
	if u.Currency != "" {
		c["currency"] = u.Currency
	}
	return c
}

func notFound(e *StoreError) error {
	if strings.Contains(e.Code, "not_found") {
		return ErrNotFound
	}
	return e
}

// ucpError is the refusal inside a UCP answer («ucp.status»: "error", with its messages), or nil.
func ucpError(body []byte) *StoreError {
	var a struct {
		UCP struct {
			Status string `json:"status"`
		} `json:"ucp"`
		Messages []ucpMessage `json:"messages"`
		Code     string       `json:"code"`
		Content  string       `json:"content"`
		Continue string       `json:"continue_url"`
	}
	if json.Unmarshal(body, &a) != nil {
		return nil
	}
	if a.UCP.Status != "error" && (a.Code == "" || a.UCP.Status != "") {
		return nil
	}
	e := &StoreError{Code: cmp.Or(a.Code, "refused"), Text: clip(a.Content), Field: a.Continue}
	for _, m := range a.Messages {
		if m.Type == "error" {
			e.Code, e.Text = cmp.Or(m.Code, e.Code), clip(m.text())
			break
		}
	}
	return e
}

type ucpMessage struct {
	Type     string          `json:"type"`
	Code     string          `json:"code"`
	Severity string          `json:"severity"`
	Content  json.RawMessage `json:"content"`
}

func (m ucpMessage) text() string { return ucpText(m.Content) }

// ucpText reads a text UCP gives as a string or as {"plain"}, {"markdown"} or {"html"}.
func ucpText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Plain    string `json:"plain"`
		Markdown string `json:"markdown"`
		HTML     string `json:"html"`
	}
	_ = json.Unmarshal(raw, &o)
	return cmp.Or(o.Plain, o.Markdown, html.UnescapeString(tags.ReplaceAllString(o.HTML, " ")))
}

var tags = regexp.MustCompile(`<[^>]*>`)

// ───── the catalogue ─────

type ucpPrice struct {
	Amount   json.Number `json:"amount"`
	Currency string      `json:"currency"`
}

func (p ucpPrice) money() Money {
	n, _ := p.Amount.Int64()
	return Money{Amount: n, Currency: p.Currency}
}

type ucpItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	PriceRange struct {
		Min ucpPrice `json:"min"`
		Max ucpPrice `json:"max"`
	} `json:"price_range"`
	Media   []ucpMedia `json:"media"`
	Options []struct {
		Name   string `json:"name"`
		Values []struct {
			Label     string `json:"label"`
			Available *bool  `json:"available"`
			Exists    *bool  `json:"exists"`
		} `json:"values"`
	} `json:"options"`
	Variants []struct {
		ID           string          `json:"id"`
		Title        string          `json:"title"`
		Price        ucpPrice        `json:"price"`
		ListPrice    ucpPrice        `json:"list_price"`
		Availability json.RawMessage `json:"availability"`
		Options      []struct {
			Name  string `json:"name"`
			Label string `json:"label"`
			Value string `json:"value"`
		} `json:"options"`
		Media       []ucpMedia `json:"media"`
		CheckoutURL string     `json:"checkout_url"`
	} `json:"variants"`
}

type ucpMedia struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

func picture(lists ...[]ucpMedia) string {
	for _, l := range lists {
		for _, m := range l {
			if (m.Type == "image" || m.Type == "") && httpsPage(m.URL) {
				return m.URL
			}
		}
	}
	return ""
}

// inStock reads an availability: {"available": true} (UCP), or a word of schema.org's. A store that lists a thing for sale
// and says nothing of its stock sells it.
func inStock(raw json.RawMessage) bool {
	var o struct {
		Available *bool  `json:"available"`
		Status    string `json:"status"`
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return stockWord(s)
	}
	if json.Unmarshal(raw, &o) != nil {
		return true
	}
	if o.Available != nil {
		return *o.Available
	}
	return stockWord(o.Status)
}

func stockWord(s string) bool {
	s = strings.ToLower(s)
	s = strings.NewReplacer("_", "", "-", "", " ", "").Replace(s[strings.LastIndex(s, "/")+1:])
	return !slices.Contains([]string{"outofstock", "soldout", "unavailable", "discontinued", "false", "no", "0"}, s)
}

const gid = "gid://shopify/"

// out is a store's id as it travels outward; in is the way back.
func (d ucpDoors) out(id string) string {
	if d.shopify {
		if rest, is := strings.CutPrefix(id, gid); is {
			if _, n, ok := strings.Cut(rest, "/"); ok && n != "" && strings.Trim(n, "0123456789") == "" {
				return n
			}
		}
	}
	return idOut.Replace(id)
}

func (d ucpDoors) in(kind, id string) string {
	if d.shopify && id != "" && strings.Trim(id, "0123456789") == "" {
		return gid + kind + "/" + id
	}
	return id
}

// scale mends a store whose amounts are not in their currency's smallest unit: WooCommerce writes them by the shop's own
// setting and says so in a warning («Amounts in this response are in 0 decimals, but the minor unit of EUR is 2 decimals»).
// 1 when all is well, 0 when it says so and how cannot be read: then no price may be told.
func scale(body []byte) int64 {
	var a struct {
		Messages []ucpMessage `json:"messages"`
	}
	_ = json.Unmarshal(body, &a)
	for _, m := range a.Messages {
		if m.Code != "amounts_not_in_minor_unit" {
			continue
		}
		n := digits.FindAllString(m.text(), -1)
		if len(n) < 2 {
			return 0
		}
		have, _ := strconv.Atoi(n[0])
		want, _ := strconv.Atoi(n[len(n)-1])
		if have > want || want > 4 {
			return 0
		}
		k := int64(1)
		for range want - have {
			k *= 10
		}
		return k
	}
	return 1
}

var digits = regexp.MustCompile(`\d+`)

func (d ucpDoors) product(p ucpItem, k int64) Product {
	o := Product{ID: d.out(p.ID), Title: p.Title, Image: picture(p.Media)}
	if httpsPage(p.URL) {
		o.URL = p.URL
	}
	o.Price = p.PriceRange.Min.money()
	for i, v := range p.Variants {
		if i == 0 && o.Image == "" {
			o.Image = picture(v.Media)
		}
		in := inStock(v.Availability)
		o.InStock = o.InStock || in
		attrs := map[string]string{}
		for _, x := range v.Options {
			if l := cmp.Or(x.Label, x.Value); x.Name != "" && l != "" {
				attrs[x.Name] = l
			}
		}
		if len(p.Variants) == 1 {
			// a product with one shape is one thing: its price is the product's, its «Default Title» is nobody's choice
			o.Price = v.Price.money()
			if l := v.ListPrice.money(); l.Amount > o.Price.Amount && l.Currency == o.Price.Currency {
				sale := o.Price
				o.Price, o.SalePrice = l, &sale
			}
		}
		o.Variants = append(o.Variants, Variant{ID: d.out(v.ID), Attributes: attrs, Price: v.Price.money(), InStock: in})
	}
	if len(p.Variants) == 0 {
		o.InStock = true
	}
	if k > 1 {
		o.Price.Amount *= k
		if o.SalePrice != nil {
			o.SalePrice.Amount *= k
		}
		for i := range o.Variants {
			o.Variants[i].Price.Amount *= k
		}
	}
	return o
}

// Shows says whether the store tells what it sells; one that cannot be asked now is believed to.
func (u *UCP) Shows(ctx context.Context) bool {
	d, err := u.ask(ctx)
	return err != nil || d.search
}

// Search asks the store's own search.
func (u *UCP) Search(ctx context.Context, q string, limit int) ([]Product, error) {
	d, err := u.ask(ctx)
	if err != nil {
		return nil, err
	}
	if !d.search {
		return nil, ErrNoCatalog
	}
	ask := map[string]any{"query": q, "pagination": map[string]any{"limit": limit}}
	if c := u.where(); len(c) > 0 {
		ask["context"] = c
	}
	body, err := u.call(ctx, d, http.MethodPost, "/catalog/search", "search_catalog", map[string]any{"catalog": ask})
	if err != nil {
		return nil, err
	}
	k := scale(body)
	if k == 0 {
		return nil, ErrNoCatalog
	}
	var a struct {
		Products []ucpItem `json:"products"`
	}
	if json.Unmarshal(body, &a) != nil {
		return nil, fmt.Errorf("%w: its search did not answer in UCP", ErrUnavailable)
	}
	out := make([]Product, 0, len(a.Products))
	for _, p := range a.Products {
		out = append(out, d.product(p, k))
	}
	return out, nil
}

// Product asks for one product with all of its variants.
func (u *UCP) Product(ctx context.Context, id string) (*Product, error) {
	d, err := u.ask(ctx)
	if err != nil {
		return nil, err
	}
	if !d.lookup {
		return nil, ErrNoCatalog
	}
	pid, _ := cutID(id)
	it, k, err := u.item(ctx, d, d.in("Product", pid), nil)
	if err != nil {
		return nil, err
	}
	p := d.product(*it, k)
	u.everyVariant(ctx, d, it, &p, k)
	return &p, nil
}

// picked is a choice of one label for some of a product's options.
type picked []map[string]string

// everyVariant fills in the variants a store left out. Shopify answers for one product with one variant of its fourteen
// sizes (seen on 2026-12-27), and tells of the others, when one is chosen, only whether they exist and are in stock. Such
// a variant goes outward by its labels («~Size=10») and gets the store's own id when it is bought. A price that differs
// from variant to variant is asked for; what still cannot be told is left out, never guessed.
func (u *UCP) everyVariant(ctx context.Context, d ucpDoors, it *ucpItem, p *Product, k int64) {
	type option struct {
		name   string
		labels []string
	}
	var opts []option
	all := 1
	for _, o := range it.Options {
		if len(o.Values) > 1 {
			x := option{name: o.Name}
			for _, v := range o.Values {
				x.labels = append(x.labels, v.Label)
			}
			opts = append(opts, x)
			all *= len(x.labels)
		}
	}
	if len(opts) == 0 || len(it.Variants) >= all {
		return
	}
	// the option with the most values is told of in one answer; every way of choosing the others is one question
	slices.SortStableFunc(opts, func(a, b option) int { return len(a.labels) - len(b.labels) })
	last := opts[len(opts)-1]
	ways := []picked{nil}
	for _, o := range opts[:len(opts)-1] {
		var next []picked
		for _, w := range ways {
			for _, l := range o.labels {
				next = append(next, append(slices.Clone(w), map[string]string{"name": o.name, "label": l}))
			}
		}
		ways = next
	}
	if len(opts) == 1 {
		ways = []picked{{{"name": last.name, "label": last.labels[0]}}}
	}
	if len(ways) > 12 {
		ways = ways[:12]
	}
	known := map[string]bool{}
	sign := func(m map[string]string) string {
		var s []string
		for _, o := range opts {
			s = append(s, o.name+"="+m[o.name])
		}
		return strings.Join(s, "|")
	}
	for _, v := range p.Variants {
		known[sign(v.Attributes)] = true
	}
	same := it.PriceRange.Min == it.PriceRange.Max && it.PriceRange.Min.Currency != ""
	found := make([][]Variant, len(ways))
	var wg sync.WaitGroup
	room := make(chan struct{}, 4)
	for i, w := range ways {
		wg.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			x, _, err := u.item(ctx, d, it.ID, w)
			if err != nil {
				return
			}
			for _, o := range x.Options {
				if o.Name != last.name {
					continue
				}
				for _, v := range o.Values {
					at := map[string]string{last.name: v.Label}
					if len(opts) > 1 {
						for _, c := range w {
							at[c["name"]] = c["label"]
						}
					}
					if v.Exists == nil || !*v.Exists || known[sign(at)] {
						continue
					}
					n := Variant{ID: idOut.Replace("~" + sign(at)), Attributes: at, Price: it.PriceRange.Min.money(), InStock: v.Available == nil || *v.Available}
					n.Price.Amount *= k
					if !same {
						one, kk, err := u.item(ctx, d, it.ID, pickedOf(at))
						if err != nil || len(one.Variants) != 1 {
							continue
						}
						n.ID, n.Price = d.out(one.Variants[0].ID), one.Variants[0].Price.money()
						n.Price.Amount *= kk
					}
					found[i] = append(found[i], n)
				}
			}
		})
	}
	wg.Wait()
	for _, f := range found {
		p.Variants = append(p.Variants, f...)
	}
	order := map[string]int{}
	for i, l := range last.labels {
		order[l] = i
	}
	slices.SortStableFunc(p.Variants, func(a, b Variant) int {
		for _, o := range opts[:len(opts)-1] {
			if c := slices.Index(o.labels, a.Attributes[o.name]) - slices.Index(o.labels, b.Attributes[o.name]); c != 0 {
				return c
			}
		}
		return order[a.Attributes[last.name]] - order[b.Attributes[last.name]]
	})
	for _, v := range p.Variants {
		p.InStock = p.InStock || v.InStock
	}
}

func pickedOf(at map[string]string) picked {
	var out picked
	for k, v := range at {
		out = append(out, map[string]string{"name": k, "label": v})
	}
	return out
}

// theVariant is the store's own id of the variant an agent named by its labels, and of no other.
func (u *UCP) theVariant(ctx context.Context, d ucpDoors, pid, labels string) (string, error) {
	want := map[string]string{}
	for _, s := range strings.Split(labels, "|") {
		if n, l, ok := strings.Cut(s, "="); ok {
			want[n] = l
		}
	}
	it, _, err := u.item(ctx, d, pid, pickedOf(want))
	if err != nil {
		return "", err
	}
	for _, v := range it.Variants {
		has := 0
		for _, o := range v.Options {
			if want[o.Name] == cmp.Or(o.Label, o.Value) {
				has++
			}
		}
		if has == len(want) {
			return v.ID, nil
		}
	}
	return "", &StoreError{Code: "unavailable", Text: clip("The store does not sell " + it.Title + " in " + strings.ReplaceAll(labels, "|", ", ") + ".")}
}

// item asks for one product, with some of its options chosen or none.
func (u *UCP) item(ctx context.Context, d ucpDoors, pid string, chosen picked) (*ucpItem, int64, error) {
	one, many := map[string]any{"id": pid}, map[string]any{"ids": []string{pid}}
	if len(chosen) > 0 {
		one["selected"] = chosen
	}
	if c := u.where(); len(c) > 0 {
		one["context"], many["context"] = c, c
	}
	body, err := u.call(ctx, d, http.MethodPost, "/catalog/product", "get_product", map[string]any{"catalog": one})
	var se *StoreError
	if (errors.As(err, &se) || errors.Is(err, ErrNotFound)) && len(chosen) == 0 {
		// a store may offer the lookup alone, which takes ids and nothing more
		if body, err = u.call(ctx, d, http.MethodPost, "/catalog/lookup", "lookup_catalog", map[string]any{"catalog": many}); err != nil {
			return nil, 0, ErrNotFound
		}
	}
	if err != nil {
		return nil, 0, err
	}
	var a struct {
		Product  ucpItem   `json:"product"`
		Products []ucpItem `json:"products"`
	}
	if json.Unmarshal(body, &a) != nil {
		return nil, 0, fmt.Errorf("%w: its catalogue did not answer in UCP", ErrUnavailable)
	}
	if a.Product.ID == "" && len(a.Products) > 0 {
		a.Product = a.Products[0]
	}
	k := scale(body)
	if a.Product.ID == "" {
		return nil, 0, ErrNotFound
	}
	if k == 0 {
		return nil, 0, ErrNoCatalog
	}
	return &a.Product, k, nil
}

// ───── the checkout ─────

// lines are what to buy in the store's own ids. UCP sells variants: a product of one shape is that shape, and one of
// many is not guessed.
func (u *UCP) lines(ctx context.Context, d ucpDoors, items []Want) ([]any, map[string]string, error) {
	out, names := make([]any, 0, len(items)), map[string]string{}
	for _, w := range items {
		pid, vid := cutID(w.ProductID)
		id := d.in("ProductVariant", vid)
		if labels, is := strings.CutPrefix(vid, "~"); is {
			own, err := u.theVariant(ctx, d, d.in("Product", pid), labels)
			if err != nil {
				return nil, nil, err
			}
			id = own
		} else if vid == "" {
			id = pid
			if d.lookup {
				p, err := u.Product(ctx, w.ProductID)
				if err != nil {
					return nil, nil, err
				}
				switch len(p.Variants) {
				case 0:
				case 1:
					id = d.in("ProductVariant", idIn.Replace(p.Variants[0].ID))
				default:
					return nil, nil, &StoreError{Code: "choice", Text: clip("Choose one of the variants of " + p.Title + ": its size, colour or the like."), Field: "variantId"}
				}
			}
		}
		names[id] = w.ProductID
		out = append(out, map[string]any{"item": map[string]any{"id": id}, "quantity": w.Quantity})
	}
	return out, names, nil
}

// wish is what to buy, for whom and where to, in UCP's shape; and by which id the agent knows each thing.
func (u *UCP) wish(ctx context.Context, d ucpDoors, in Input, cart bool) (map[string]any, map[string]string, error) {
	lines, names, err := u.lines(ctx, d, in.Items)
	if err != nil {
		return nil, nil, err
	}
	w := map[string]any{"line_items": lines}
	if c := u.where(); len(c) > 0 {
		w["context"] = c
	}
	if u.Currency != "" && !cart {
		w["currency"] = u.Currency
	}
	first, last := "", ""
	if b := in.Buyer; b != nil {
		if first, last = b.First, b.Last; first == "" && last == "" {
			first, last, _ = strings.Cut(b.Name, " ")
		}
		who := map[string]any{}
		for k, v := range map[string]string{"email": b.Email, "phone_number": b.Phone, "first_name": first, "last_name": last} {
			if v != "" {
				who[k] = v
			}
		}
		if len(who) > 0 {
			w["buyer"] = who
		}
	}
	if a := in.Address; a != nil && !cart {
		to := map[string]any{}
		for k, v := range map[string]string{"street_address": a.Line, "address_locality": a.City, "address_region": a.Region, "postal_code": a.Postcode, "address_country": a.Country, "first_name": first, "last_name": last} {
			if v != "" {
				to[k] = v
			}
		}
		if r := strings.TrimSpace(a.Recipient); r != "" {
			to["first_name"], to["last_name"], _ = strings.Cut(r, " ")
		}
		if a.Phone != "" {
			to["phone_number"] = a.Phone
		}
		w["fulfillment"] = map[string]any{"methods": []any{map[string]any{"type": "shipping", "destinations": []any{to}}}}
	}
	return w, names, nil
}

// Open makes the store's own cart, which gives the page to finish on at once and wants nothing of the buyer. With a buyer
// or an address it makes a checkout, whose page opens filled in; WooCommerce gives that page only when the checkout is
// completed, and Shopify limits how many stores one machine may open checkouts at, so the cart stands behind it.
func (u *UCP) Open(ctx context.Context, in Input) (*Theirs, error) {
	d, err := u.ask(ctx)
	if err != nil {
		return nil, err
	}
	if !d.checkout && !d.cart {
		return nil, fmt.Errorf("%w: the store sells nothing through UCP", ErrUnavailable)
	}
	open := func(cart bool) (*Theirs, error) {
		w, names, err := u.wish(ctx, d, in, cart)
		if err != nil {
			return nil, err
		}
		if cart {
			body, err := u.call(ctx, d, http.MethodPost, "/carts", "create_cart", map[string]any{"cart": w})
			if err != nil {
				return nil, err
			}
			return d.theirs(body, cartID, names)
		}
		body, err := u.call(ctx, d, http.MethodPost, "/checkout-sessions", "create_checkout", map[string]any{"checkout": w})
		if err != nil {
			return nil, err
		}
		return d.theirs(body, "", names)
	}
	filled := in.Buyer != nil || in.Address != nil
	if !d.cart {
		return open(false)
	}
	if !d.checkout {
		return open(true)
	}
	t, err := open(!filled)
	var se *StoreError
	if err == nil && t.Continue != "" || errors.As(err, &se) && (soldOut(se) || se.Code == "choice") || ctx.Err() != nil {
		return t, err
	}
	other, oerr := open(filled)
	switch {
	case err != nil && oerr != nil:
		return nil, err
	case err != nil:
		return other, nil
	case oerr == nil: // the checkout, with the page of the cart
		t.Continue = other.Continue
	}
	return t, nil
}

// a cart's id is marked, so that a change and a look go back to the cart
const cartID = "cart:"

func soldOut(e *StoreError) bool {
	return strings.Contains(e.Code, "stock") || strings.Contains(e.Code, "unavailable") || strings.Contains(e.Code, "quantity")
}

// Change gives the store the whole wish again: UCP replaces a checkout, it does not patch it.
func (u *UCP) Change(ctx context.Context, id string, in Input) (*Theirs, error) {
	d, err := u.ask(ctx)
	if err != nil {
		return nil, err
	}
	id, isCart := strings.CutPrefix(id, cartID)
	w, names, err := u.wish(ctx, d, in, isCart)
	if err != nil {
		return nil, err
	}
	key, path, tool, mark := "checkout", "/checkout-sessions/", "update_checkout", ""
	if isCart {
		key, path, tool, mark = "cart", "/carts/", "update_cart", cartID
	}
	if d.rest != "" {
		w["id"] = id
	}
	body, err := u.call(ctx, d, http.MethodPut, path+url.PathEscape(id), tool, map[string]any{"id": id, key: w})
	if errors.Is(err, ErrNotFound) { // the store let it go: a new one with the same wish
		return u.Open(ctx, in)
	}
	if err != nil {
		return nil, err
	}
	return d.theirs(body, mark, names)
}

// Look reads the checkout as it stands.
func (u *UCP) Look(ctx context.Context, id string) (*Theirs, error) {
	d, err := u.ask(ctx)
	if err != nil {
		return nil, err
	}
	id, isCart := strings.CutPrefix(id, cartID)
	path, tool, mark := "/checkout-sessions/", "get_checkout", ""
	if isCart {
		path, tool, mark = "/carts/", "get_cart", cartID
	}
	body, err := u.call(ctx, d, http.MethodGet, path+url.PathEscape(id), tool, map[string]any{"id": id})
	if err != nil {
		return nil, err
	}
	return d.theirs(body, mark, nil)
}

// Drop lets the store's checkout go.
func (u *UCP) Drop(ctx context.Context, id string) error {
	d, err := u.ask(ctx)
	if err != nil {
		return err
	}
	id, isCart := strings.CutPrefix(id, cartID)
	path, tool := "/checkout-sessions/", "cancel_checkout"
	if isCart {
		path, tool = "/carts/", "cancel_cart"
	}
	_, err = u.call(ctx, d, http.MethodPost, path+url.PathEscape(id)+"/cancel", tool, map[string]any{"id": id})
	return err
}

// theirs reads a UCP checkout or cart, bare or in a wrapper of its own name (Shopify's papers show one, its schema none).
func (d ucpDoors) theirs(body []byte, mark string, names map[string]string) (*Theirs, error) {
	var in struct {
		ID       string          `json:"id"`
		Cart     json.RawMessage `json:"cart"`
		Checkout json.RawMessage `json:"checkout"`
	}
	k := scale(body)
	if json.Unmarshal(body, &in) == nil && in.ID == "" && (len(in.Cart) > 0 || len(in.Checkout) > 0) {
		body = in.Checkout
		if len(in.Cart) > 0 {
			body = in.Cart
		}
	}
	if k == 0 {
		return nil, fmt.Errorf("%w: its amounts cannot be told", ErrUnavailable)
	}
	var c struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Currency string `json:"currency"`
		Lines    []struct {
			ID   string `json:"id"`
			Item struct {
				ID    string      `json:"id"`
				Title string      `json:"title"`
				Price json.Number `json:"price"`
			} `json:"item"`
			Quantity int        `json:"quantity"`
			Totals   []ucpTotal `json:"totals"`
		} `json:"line_items"`
		Totals   []ucpTotal   `json:"totals"`
		Continue string       `json:"continue_url"`
		Messages []ucpMessage `json:"messages"`
		Order    struct {
			ID        string `json:"id"`
			Permalink string `json:"permalink_url"`
		} `json:"order"`
	}
	if json.Unmarshal(body, &c) != nil || c.ID == "" {
		return nil, fmt.Errorf("%w: it did not answer with a UCP checkout", ErrUnavailable)
	}
	t := &Theirs{ID: mark + c.ID, Currency: strings.ToUpper(c.Currency), Continue: c.Continue, Order: c.Order.ID}
	if httpsPage(c.Order.Permalink) {
		t.OrderURL = c.Order.Permalink
	}
	if mark == cartID && c.Status == "" { // a cart is finished on its own page, whenever the buyer likes
		c.Status = "requires_escalation"
	}
	switch c.Status {
	case "completed", "canceled", "complete_in_progress", "requires_escalation":
		t.Status = c.Status
	case "ready_for_complete": // an agent with a purse could pay now; the buyer does it on the store's page
		t.Status = "requires_escalation"
	default:
		t.Status = "incomplete"
	}
	for _, l := range c.Lines {
		unit, _ := l.Item.Price.Int64()
		// a line names the variant alone: by the id the agent asked for it, else as «:variant», which goes back as it came
		o := Line{ID: l.ID, ProductID: cmp.Or(names[l.Item.ID], ":"+d.out(l.Item.ID)), Title: l.Item.Title, Quantity: l.Quantity, Unit: unit, Total: unit * int64(l.Quantity)}
		if n, has := totalOf(l.Totals, "total", "subtotal"); has {
			o.Total = n
		}
		t.Lines = append(t.Lines, o)
	}
	t.Total, _ = totalOf(c.Totals, "total", "subtotal")
	for _, x := range c.Totals {
		n, _ := x.Amount.Int64()
		t.Totals = append(t.Totals, dcpTotalOf(x, n))
	}
	if k > 1 {
		t.Total *= k
		for i := range t.Lines {
			t.Lines[i].Unit, t.Lines[i].Total = t.Lines[i].Unit*k, t.Lines[i].Total*k
		}
		for i := range t.Totals {
			t.Totals[i].Amount *= k
		}
	}
	var say []string
	for _, m := range c.Messages {
		if s := clip(m.text()); s != "" && m.Type != "info" && len(say) < 3 {
			say = append(say, s)
		}
	}
	t.Note = strings.Join(say, " ")
	return t, nil
}

type ucpTotal struct {
	Type        string      `json:"type"`
	DisplayText string      `json:"display_text"`
	Label       string      `json:"label"`
	Amount      json.Number `json:"amount"`
}

func totalOf(list []ucpTotal, types ...string) (int64, bool) {
	for _, want := range types {
		for _, x := range list {
			if x.Type == want {
				n, err := x.Amount.Int64()
				return n, err == nil
			}
		}
	}
	return 0, false
}

// dcpTotalOf is one row of a store's sums in DCP's words. A discount is below zero in DCP and in UCP since 2026-04-08, and
// above it in ACP and in UCP before.
func dcpTotalOf(x ucpTotal, n int64) Total {
	t := Total{Type: dcpTotal(x.Type), Label: cmp.Or(x.DisplayText, x.Label), Amount: n}
	if (t.Type == "discount" || t.Type == "items_discount") && n > 0 {
		t.Amount = -n
	}
	return t
}

// dcpTotal is a total's type in DCP's words (total@1).
func dcpTotal(s string) string {
	switch s {
	case "fulfillment", "shipping":
		return "delivery"
	case "items_base_amount":
		return "subtotal"
	}
	return s
}
