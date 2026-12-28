package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP reads a store that has an MCP server and no commerce language: MCP says how a tool is called, never what a shop's
// tools are. So its tools are read as an agent would read them, by their names and what they take: one that searches
// products, one that tells of one, one that opens a cart or a checkout. What cannot be told is left out, never guessed:
// a store with a search alone is still found, and its buyer finishes on the product's own page.
type MCP struct {
	At       string // the server's address, https://shop/mcp
	Shop     string // the store's home page
	Title    string // the store's name
	Currency string // the store's currency, for prices that carry none
	Header   http.Header
	HTTP     *http.Client
	Now      func() time.Time

	mu      sync.Mutex
	session *mcp.ClientSession
	tools   shopTools
	at      time.Time
	err     error
	seen    map[string]Product // what the searches showed, for a store with no tool for one product
}

type shopTool struct {
	Name  string
	Props map[string]toolProp
	Need  []string
}

type toolProp struct {
	Type       any                 `json:"type"`
	Enum       []any               `json:"enum"`
	Items      *toolProp           `json:"items"`
	Properties map[string]toolProp `json:"properties"`
	Required   []string            `json:"required"`
}

func (p toolProp) is(t string) bool {
	switch x := p.Type.(type) {
	case string:
		return x == t
	case []any:
		return slices.Contains(x, any(t))
	}
	return false
}

type shopTools struct {
	name                    string
	search, one, open, look *shopTool
	ucp                     bool // its tools are UCP's own: the UCP reader reads it
}

// Speaks says which language the store speaks.
func (m *MCP) Speaks() string { return "mcp" }

func (m *MCP) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Name is the store's name.
func (m *MCP) Name(ctx context.Context) string {
	if m.Title != "" {
		return m.Title
	}
	return strings.TrimPrefix(hostOf(cmp.Or(m.Shop, m.At)), "www.")
}

type withHeader struct {
	next http.RoundTripper
	h    http.Header
}

func (w withHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range w.h {
		r.Header[k] = v
	}
	return w.next.RoundTrip(r)
}

// ask connects once and reads the tools once an hour (a minute after a failure).
func (m *MCP) ask(ctx context.Context) (*mcp.ClientSession, shopTools, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := time.Hour
	if m.err != nil {
		keep = time.Minute
	}
	if !m.at.IsZero() && m.now().Sub(m.at) < keep {
		return m.session, m.tools, m.err
	}
	if m.session != nil {
		_ = m.session.Close()
		m.session = nil
	}
	hc := from{hc: m.HTTP}.client()
	if len(m.Header) > 0 {
		c := *hc
		c.Transport = withHeader{cmp.Or[http.RoundTripper](c.Transport, http.DefaultTransport), m.Header}
		hc = &c
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "dcp-bridge", Version: "1.0.0"}, nil)
	// the session outlives this call; the call's own time still bounds the greeting
	done, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer context.AfterFunc(ctx, stop)()
	s, err := c.Connect(done, &mcp.StreamableClientTransport{Endpoint: m.At, HTTPClient: hc, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	var list *mcp.ListToolsResult
	if err == nil {
		list, err = s.ListTools(ctx, nil)
	}
	if err != nil {
		stop()
		if ctx.Err() != nil {
			return nil, shopTools{}, err
		}
		m.err, m.at = fmt.Errorf("%w: its MCP server: %v", ErrUnavailable, err), m.now()
		return nil, shopTools{}, m.err
	}
	m.session, m.tools, m.err, m.at = s, readTools(list.Tools), nil, m.now()
	return m.session, m.tools, nil
}

var (
	searchName = regexp.MustCompile(`(?i)(search|find|query|browse)[^a-z]*[a-z_.]*(product|catalog|item|shop|store)|(product|catalog|item)[a-z]*[_. -]?(search|query|find|list)|^(list|get)[_. -]?(all[_. -]?)?(products|items|catalog)$|^search$`)
	oneName    = regexp.MustCompile(`(?i)^(get|fetch|show|read|view|lookup)?[_. -]?(product|item)s?[_. -]?(details?|info|by[_. -]?id|get|lookup)?$`)
	openName   = regexp.MustCompile(`(?i)(create|start|begin|open|make|new)[_. -]?(a[_. -]?)?(checkout|cart|basket)|(checkout|cart)[_. -]?(create|start)|^update_cart$|(create|get)[_. -]?(checkout|payment|cart)[_. -]?(url|link)`)
	lookName   = regexp.MustCompile(`(?i)^(get|show|view|read)[_. -]?(checkout|cart)$`)
	notShops   = regexp.MustCompile(`(?i)polic|faq|location|review|order|customer|delete|remove|admin|image|upload|coupon`)
)

func readTools(list []*mcp.Tool) shopTools {
	var out shopTools
	names := map[string]bool{}
	for _, t := range list {
		names[t.Name] = true
		if notShops.MatchString(t.Name) {
			continue
		}
		s := &shopTool{Name: t.Name}
		var sc toolProp
		if b, err := json.Marshal(t.InputSchema); err == nil {
			_ = json.Unmarshal(b, &sc)
		}
		s.Props, s.Need = sc.Properties, sc.Required
		switch {
		case out.search == nil && searchName.MatchString(t.Name) && s.key(queryKeys...) != "":
			out.search = s
		case out.one == nil && oneName.MatchString(t.Name) && s.key(idKeys...) != "":
			out.one = s
		case out.look == nil && lookName.MatchString(t.Name):
			out.look = s
		case openName.MatchString(t.Name) && (out.open == nil || strings.Contains(strings.ToLower(t.Name), "checkout")) && s.lines() != "":
			out.open = s
		}
	}
	out.ucp = names["search_catalog"] && names["get_product"] && names["create_checkout"]
	return out
}

var (
	queryKeys    = []string{"query", "q", "search", "search_query", "searchQuery", "keyword", "keywords", "term", "search_term", "searchTerm", "text", "name", "title"}
	limitKeys    = []string{"limit", "first", "per_page", "perPage", "page_size", "pageSize", "count", "max_results", "maxResults", "num_results", "top"}
	idKeys       = []string{"product_id", "productId", "id", "item_id", "itemId", "sku", "handle", "slug", "url"}
	variantKeys  = []string{"product_variant_id", "variant_id", "variantId", "merchandise_id", "merchandiseId", "variationId", "variation_id"}
	lineKeys     = []string{"items", "line_items", "lineItems", "add_items", "addItems", "lines", "products", "cart_items"}
	quantityKeys = []string{"quantity", "qty", "count", "amount"}
	pageKeys     = []string{"continue_url", "continueUrl", "checkout_url", "checkoutUrl", "payment_url", "paymentUrl", "pay_url", "payUrl", "cart_url", "cartUrl", "redirect_url", "url", "permalink"}
)

func keyIn(props map[string]toolProp, keys []string) string {
	for _, k := range keys {
		if _, has := props[k]; has {
			return k
		}
	}
	return ""
}

func (t *shopTool) key(keys ...string) string { return keyIn(t.Props, keys) }

// lines is the name of the list a cart tool takes its things in, or "".
func (t *shopTool) lines() string {
	k := t.key(lineKeys...)
	if p := t.Props[k]; k != "" && p.Items != nil && (keyIn(p.Items.Properties, idKeys) != "" || keyIn(p.Items.Properties, variantKeys) != "") {
		return k
	}
	return ""
}

// fill gives a required argument nobody told us of its plainest value, so that one odd field does not close the store.
func (t *shopTool) fill(args map[string]any) map[string]any {
	for _, k := range t.Need {
		if _, has := args[k]; has {
			continue
		}
		switch p := t.Props[k]; {
		case len(p.Enum) > 0:
			args[k] = p.Enum[0]
		case p.is("boolean"):
			args[k] = false
		case p.is("integer"), p.is("number"):
			args[k] = 1
		case p.is("array"):
			args[k] = []any{}
		case p.is("object"):
			args[k] = map[string]any{}
		default:
			args[k] = "A shopper's assistant is asking."
		}
	}
	return args
}

// call runs one tool and gives its data. A session the server forgot is opened once more.
func (m *MCP) call(ctx context.Context, name string, args map[string]any) (any, error) {
	for try := 0; ; try++ {
		s, _, err := m.ask(ctx)
		if err != nil {
			return nil, err
		}
		r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			if try == 0 && ctx.Err() == nil && (errors.Is(err, mcp.ErrSessionMissing) || errors.Is(err, mcp.ErrConnectionClosed)) {
				m.mu.Lock()
				m.at = time.Time{}
				m.mu.Unlock()
				continue
			}
			return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		return resultOf(r)
	}
}

func resultOf(r *mcp.CallToolResult) (any, error) {
	var text string
	for _, c := range r.Content {
		if t, is := c.(*mcp.TextContent); is {
			text += t.Text
		}
	}
	if r.IsError {
		return nil, &StoreError{Code: "refused", Text: clip(text)}
	}
	read := func(b []byte) (any, bool) {
		var v any
		d := json.NewDecoder(strings.NewReader(string(b)))
		d.UseNumber()
		err := d.Decode(&v)
		_, plain := v.(string)
		return v, err == nil && !plain
	}
	if r.StructuredContent != nil {
		if b, err := json.Marshal(r.StructuredContent); err == nil {
			if v, ok := read(b); ok {
				return v, nil
			}
		}
	}
	if v, ok := read([]byte(strings.TrimSpace(text))); ok {
		return v, nil
	}
	return nil, ErrNoCatalog // an answer in prose: a person can read it, a price must not be guessed out of it
}

// ───── reading an unknown shop's words ─────

func at(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, has := m[k]; has && v != nil {
			return v
		}
	}
	return nil
}

// things are the products in an answer, wherever it keeps them.
func things(v any, depth int) []map[string]any {
	if depth > 6 {
		return nil
	}
	switch x := v.(type) {
	case []any:
		var out []map[string]any
		for _, e := range x {
			m, is := e.(map[string]any)
			if !is {
				return nil
			}
			if n, has := m["node"].(map[string]any); has { // GraphQL's edges
				m = n
			}
			if word(at(m, "title", "name", "product_name", "productName")) == "" || at(m, idKeys...) == nil && at(m, "link", "permalink") == nil {
				return nil
			}
			out = append(out, m)
		}
		return out
	case map[string]any:
		for _, k := range []string{"products", "items", "results", "hits", "data", "edges", "nodes", "catalog", "product", "result"} {
			if in, has := x[k]; has {
				if got := things(in, depth+1); len(got) > 0 {
					return got
				}
				if one, is := in.(map[string]any); is && word(at(one, "title", "name")) != "" {
					return []map[string]any{one}
				}
			}
		}
		if word(at(x, "title", "name", "product_name")) != "" && at(x, idKeys...) != nil {
			return []map[string]any{x}
		}
	}
	return nil
}

// moneyOf reads a price. A whole number beside a currency in one object is in the smallest unit, as Stripe, UCP, ACP and
// DCP write it; a bare number, a decimal and a text («129.00») are in the currency's own.
func moneyOf(v any, cur string) (Money, bool) {
	switch x := v.(type) {
	case map[string]any:
		cur = strings.ToUpper(cmp.Or(word(at(x, "currency", "currencyCode", "currency_code")), cur))
		if a, has := x["amount"]; has {
			if n, is := a.(json.Number); is && !strings.ContainsAny(n.String(), ".eE") {
				i, err := n.Int64()
				return Money{Amount: i, Currency: cur}, err == nil
			}
			return moneyOf(a, cur)
		}
		return moneyOf(at(x, "value", "price", "min", "current", "sale"), cur)
	case json.Number:
		f, err := x.Float64()
		return Money{Amount: int64(math.Round(f * math.Pow10(minorDigits(cur)))), Currency: strings.ToUpper(cur)}, err == nil && f >= 0
	case string:
		return parsePrice(x, cur)
	}
	return Money{}, false
}

func stockOf(m map[string]any) (in, said bool) {
	switch v := at(m, "in_stock", "inStock", "available", "is_available", "isAvailable", "availableForSale", "available_for_sale", "availability", "stock_status", "stockStatus", "is_in_stock").(type) {
	case bool:
		return v, true
	case string:
		return stockWord(v), true
	case map[string]any:
		if b, is := v["available"].(bool); is {
			return b, true
		}
	}
	if n, is := at(m, "stock", "stock_quantity", "stockQuantity", "inventory", "inventory_quantity", "quantity_available").(json.Number); is {
		f, _ := n.Float64()
		return f > 0, true
	}
	return true, false
}

func linkOf(v any) string {
	switch x := v.(type) {
	case string:
		if httpsPage(x) {
			return x
		}
	case []any:
		if len(x) > 0 {
			return linkOf(x[0])
		}
	case map[string]any:
		return linkOf(at(x, "url", "src", "href", "original", "large"))
	}
	return ""
}

func attrsOf(m map[string]any) map[string]string {
	out := map[string]string{}
	switch x := at(m, "attributes", "selected_options", "selectedOptions", "options", "option_values").(type) {
	case map[string]any:
		for k, v := range x {
			if s := word(v); s != "" {
				out[k] = s
			}
		}
	case []any:
		for _, e := range x {
			if o, is := e.(map[string]any); is {
				if k, v := word(at(o, "name", "key")), word(at(o, "value", "label", "option")); k != "" && v != "" {
					out[k] = v
				}
			}
		}
	}
	return out
}

func (m *MCP) product(x map[string]any, cur string) (Product, bool) {
	cur = cmp.Or(word(at(x, "currency", "currencyCode", "currency_code")), cur, m.Currency)
	id := word(at(x, "product_id", "productId", "id", "item_id", "sku", "handle", "slug"))
	p := Product{Title: word(at(x, "title", "name", "product_name", "productName")), URL: linkOf(at(x, "url", "link", "permalink", "product_url", "productUrl", "onlineStoreUrl"))}
	if id == "" {
		id = p.URL
	}
	p.ID = idOut.Replace(id)
	p.Image = linkOf(at(x, "image", "image_url", "imageUrl", "featured_image", "featuredImage", "thumbnail", "images", "media"))
	var ok bool
	if p.Price, ok = moneyOf(at(x, "price", "current_price", "currentPrice", "price_range", "priceRange", "amount"), cur); !ok {
		for _, k := range []string{"price_cents", "priceCents", "unit_amount"} {
			if n, is := x[k].(json.Number); is && !ok {
				i, err := n.Int64()
				p.Price, ok = Money{Amount: i, Currency: strings.ToUpper(cur)}, err == nil
			}
		}
	}
	if s, has := moneyOf(at(x, "sale_price", "salePrice"), cur); has && ok && s.Amount > 0 && s.Amount < p.Price.Amount && s.Currency == p.Price.Currency {
		p.SalePrice = &s
	} else if was, has := moneyOf(at(x, "regular_price", "regularPrice", "compare_at_price", "compareAtPrice", "list_price"), cur); has && ok && was.Amount > p.Price.Amount && was.Currency == p.Price.Currency {
		now := p.Price
		p.Price, p.SalePrice = was, &now
	}
	in, said := stockOf(x)
	p.InStock = in
	vs, _ := at(x, "variants", "variations").([]any)
	if w, is := at(x, "variants").(map[string]any); is && vs == nil {
		vs, _ = at(w, "nodes", "edges").([]any)
	}
	any1 := false
	for _, e := range vs {
		v, is := e.(map[string]any)
		if n, has := v["node"].(map[string]any); has {
			v = n
		}
		if vid := word(at(v, append(slices.Clone(variantKeys), "id", "sku")...)); is && vid != "" {
			price, has := moneyOf(at(v, "price", "amount"), cur)
			if !has {
				price = p.Effective()
			}
			vin, _ := stockOf(v)
			any1 = any1 || vin
			attrs := attrsOf(v)
			if t := word(at(v, "title", "name")); len(attrs) == 0 && t != "" && t != "Default Title" {
				attrs["Option"] = t
			}
			p.Variants = append(p.Variants, Variant{ID: idOut.Replace(vid), Attributes: attrs, Price: price, InStock: vin})
			if !ok || p.Price.Currency == "" {
				p.Price, ok = price, has
			}
		}
	}
	if len(p.Variants) > 0 && !said {
		p.InStock = any1
	}
	return p, p.Title != "" && ok && p.Price.Currency != ""
}

func (m *MCP) products(v any) []Product {
	cur := ""
	if top, is := v.(map[string]any); is {
		cur = word(at(top, "currency", "currencyCode", "currency_code"))
	}
	var out []Product
	for _, x := range things(v, 0) {
		if p, ok := m.product(x, cur); ok {
			out = append(out, p)
		}
	}
	return out
}

// Search asks the store's own search tool.
func (m *MCP) Search(ctx context.Context, q string, limit int) ([]Product, error) {
	_, t, err := m.ask(ctx)
	if err != nil {
		return nil, err
	}
	if t.search == nil {
		return nil, ErrNoCatalog
	}
	args := map[string]any{t.search.key(queryKeys...): q}
	if k := t.search.key(limitKeys...); k != "" {
		args[k] = limit
	}
	v, err := m.call(ctx, t.search.Name, t.search.fill(args))
	if err != nil {
		return nil, err
	}
	out := m.products(v)
	if len(out) == 0 && len(things(v, 0)) > 0 {
		return nil, ErrNoCatalog // it names things without a price that can be read
	}
	m.mu.Lock()
	if m.seen == nil || len(m.seen) > 5000 {
		m.seen = map[string]Product{}
	}
	for _, p := range out {
		m.seen[p.ID] = p
	}
	m.mu.Unlock()
	return out, nil
}

// Product asks for one product; a store with no such tool is asked for what its search showed.
func (m *MCP) Product(ctx context.Context, id string) (*Product, error) {
	_, t, err := m.ask(ctx)
	if err != nil {
		return nil, err
	}
	pid, _, _ := strings.Cut(id, ":")
	m.mu.Lock()
	was, known := m.seen[pid]
	m.mu.Unlock()
	if t.one != nil {
		key, val := t.one.key(idKeys...), idIn.Replace(pid)
		if key == "url" && known {
			val = was.URL
		}
		v, err := m.call(ctx, t.one.Name, t.one.fill(map[string]any{key: val}))
		if err == nil {
			for _, p := range m.products(v) {
				if p.ID == pid || !known {
					return &p, nil
				}
			}
		}
		var se *StoreError
		if err != nil && !errors.As(err, &se) && !errors.Is(err, ErrNoCatalog) {
			return nil, err
		}
	}
	if known {
		return &was, nil
	}
	return nil, ErrNotFound
}

// ───── the cart ─────

// Open puts the lines in the store's own cart when it has a tool for it. A store without one still sells: the lines are a
// wish, and the buyer finishes on the product's own page.
func (m *MCP) Open(ctx context.Context, in Input) (*Theirs, error) { return m.cart(ctx, "", in) }

// Change opens it again with the whole wish.
func (m *MCP) Change(ctx context.Context, id string, in Input) (*Theirs, error) {
	return m.cart(ctx, id, in)
}

func (m *MCP) cart(ctx context.Context, _ string, in Input) (*Theirs, error) {
	_, t, err := m.ask(ctx)
	if err != nil {
		return nil, err
	}
	o := &Theirs{Status: "requires_escalation"}
	for _, w := range in.Items {
		p, err := m.Product(ctx, w.ProductID)
		if err != nil {
			return nil, err
		}
		price, title := p.Effective(), p.Title
		if _, vid, _ := strings.Cut(w.ProductID, ":"); vid != "" {
			for _, v := range p.Variants {
				if v.ID == vid {
					price = v.Price
				}
			}
		} else if len(p.Variants) > 1 {
			return nil, &StoreError{Code: "choice", Text: clip("Choose one of the variants of " + p.Title + "."), Field: "variantId"}
		}
		o.Lines = append(o.Lines, Line{ID: strconv.Itoa(len(o.Lines) + 1), ProductID: w.ProductID, Title: title, Quantity: w.Quantity, Unit: price.Amount, Total: price.Amount * int64(w.Quantity)})
		o.Total, o.Currency = o.Total+price.Amount*int64(w.Quantity), cmp.Or(o.Currency, price.Currency)
		o.Continue = cmp.Or(o.Continue, p.URL)
	}
	if t.open != nil {
		if v, err := m.call(ctx, t.open.Name, t.open.fill(t.open.wish(ctx, m, in))); err == nil {
			o.theirAnswer(v)
		} else {
			var se *StoreError
			if errors.As(err, &se) && soldOut(se) {
				return nil, err
			}
		}
	}
	o.Continue = cmp.Or(o.Continue, m.Shop)
	return o, nil
}

// wish is the arguments of a cart tool, by the names it takes them under.
func (t *shopTool) wish(ctx context.Context, m *MCP, in Input) map[string]any {
	k := t.lines()
	props := t.Props[k].Items.Properties
	pk, vk, qk := keyIn(props, idKeys), keyIn(props, variantKeys), keyIn(props, quantityKeys)
	list := []any{}
	for _, w := range in.Items {
		pid, vid := cutID(w.ProductID)
		if vid == "" && vk != "" { // a cart of variants wants the one shape a plain product has
			if p, err := m.Product(ctx, w.ProductID); err == nil && len(p.Variants) == 1 {
				vid = idIn.Replace(p.Variants[0].ID)
			}
		}
		line := map[string]any{}
		if pk != "" {
			line[pk] = pid
		}
		if vk != "" && vid != "" {
			line[vk] = vid
		} else if vid != "" && pk != "" {
			line[pk] = w.ProductID // a store of the bridge's own kind takes «product:variant»
		}
		if qk != "" {
			line[qk] = w.Quantity
		}
		list = append(list, line)
	}
	args := map[string]any{k: list}
	set := func(v string, keys ...string) {
		if key := t.key(keys...); key != "" && v != "" {
			args[key] = v
		}
	}
	if b := in.Buyer; b != nil {
		set(b.Email, "email", "buyer_email", "customer_email")
		set(b.Phone, "phone", "phone_number")
		set(b.Name, "name", "full_name", "customer_name")
	}
	if a := in.Address; a != nil {
		if p, has := t.Props["address"]; has && p.is("string") || !has {
			set(a.Line, "address", "address1", "street", "line1", "street_address")
			set(a.City, "city")
			set(a.Region, "region", "state", "province")
			set(a.Postcode, "postcode", "postal_code", "zip")
			set(a.Country, "country", "country_code")
		}
	}
	return args
}

// theirAnswer takes the page to finish on, and the store's own total, out of a cart tool's answer.
func (o *Theirs) theirAnswer(v any) {
	page, total := "", Money{}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		x, is := v.(map[string]any)
		if !is || depth > 4 {
			return
		}
		for _, k := range pageKeys {
			if page == "" {
				page = linkOf(x[k])
			}
		}
		if o.ID == "" {
			o.ID = word(at(x, "id", "cart_id", "cartId", "checkout_id", "checkoutId"))
		}
		if total.Amount == 0 {
			if n, is := x["total"].(json.Number); is && word(x["currency"]) != "" && page != "" && !strings.Contains(n.String(), ".") && strings.Contains(fmt.Sprint(x["lines"]), "quantity") {
				i, _ := n.Int64() // the bridge's own kind: {"total": 12900, "currency": "EUR", "lines": […]}
				total = Money{Amount: i, Currency: word(x["currency"])}
			} else if m, ok := moneyOf(at(x, "total", "total_amount", "totalAmount", "total_price"), cmp.Or(word(x["currency"]), o.Currency)); ok {
				total = m
			}
		}
		for _, k := range []string{"cart", "checkout", "data", "result", "cost"} {
			walk(x[k], depth+1)
		}
	}
	walk(v, 0)
	if page != "" {
		o.Continue = page
	}
	if total.Amount > 0 && strings.EqualFold(cmp.Or(total.Currency, o.Currency), o.Currency) {
		o.Total = total.Amount
	}
}

// Look asks the store when it has a tool for it; nil says that nothing new is known.
func (m *MCP) Look(context.Context, string) (*Theirs, error) { return nil, nil }

// Drop has nothing to let go of: a cart nobody finishes ends by itself at the store.
func (m *MCP) Drop(context.Context, string) error { return nil }
