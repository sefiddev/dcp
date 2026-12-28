// Package bridge lets a DCP store answer agents that speak UCP (REST), ACP or plain MCP, so an assistant built on
// any of them reaches the store without the store writing a line for it (Sefid decision 0251; Soroush 2026-12-11:
// «همرو انجام بده», after «پل به UCP و ACP و MCP، که ChatGPT و جمنای هم به فروشگاه‌های DCP برسن»).
//
// The bridge is a DCP agent towards the store (its own identity, pinned by the store like any agent) and a UCP, ACP
// and MCP server towards the outside agent. Everything an outside agent asks becomes the store's own DCP tools
// (products.search, products.get, cart.*, signin.*, addresses.add, checkout.start, orders.get). DCP has no
// agent-executed payment: the buyer signs in with the store's own code and pays on the store's own page. So a
// checkout here ends in UCP's and ACP's own «requires_escalation» with a continue_url: a short page of the bridge
// where the buyer types the code the store sent, then goes to the store's pay link.
//
// What the outside agent gets is its own protocol's security, not DCP's: the bridge reads what it carries (it is
// the TLS end of that side). The store side stays sealed.
package bridge

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/sefiddev/dcp/go/oa"
)

// Bridge serves one DCP store under Base.
type Bridge struct {
	Client    *oa.Client    // the bridge's DCP agent; the store must accept its identity
	Store     string        // the store's discovery URL (https://shop/.well-known/open-action.json)
	PollEvery time.Duration // see pollEvery
	// Source is the store when it does not speak DCP (source.go): then Client is not used, and Store is only its address
	Source Source
	// Business, with a Source, is the store in DCP's own words (dcp.go): served at /.well-known/dcp.json and /dcp
	Business *oa.Server
	// TermsURL is the store's terms page; UCP and ACP checkouts link it only when it is set, never the home page
	// in its place (bug 4769)
	TermsURL string
	Base     string   // the bridge's public URL for this store, no trailing slash
	Name     string   // the store's name, for the profile and the page; "" takes the document's
	Sessions Sessions // where checkouts live; nil keeps them in memory
	ACPToken string   // the bearer token ACP agents send (ACP requires one); "" turns the ACP face off
	// OnCall, when set, hears every call to the store: its tool, time and error (nil, a *StoreError or a failure),
	// for the host's metrics and log; never the arguments or the buyer
	OnCall func(ctx context.Context, tool string, took time.Duration, err error)
	// OnDone, when set, hears the same call with what it was about: the tool's arguments and the store's answer, for
	// the store owner's own record of what each agent did (Sefid's agents' ledger). The buyer's identity and the
	// session never reach it (they travel in the call's options, not its arguments).
	OnDone func(ctx context.Context, c Done)
	Now    func() time.Time

	once     sync.Once
	mem      *MemorySessions
	mu       sync.Mutex
	toolList []oa.ToolDef // the store's tools/list
	toolsAt  time.Time
	forms    map[string]cachedForm  // the store's address form by country
	sent     map[string][]time.Time // codes by contact, the last hour
	cur      string                 // the store's currency, when its prices carry none
	curAt    time.Time
	a2a2     *a2aState      // A2A contexts and the messages seen
	stripes  [64]sync.Mutex // one change at a time per checkout, in this process (bug 4138)
}

// lockCheckout makes the read, change and write of one checkout one step in this process: two requests on the same
// checkout (two code checks, an update and a cancel) run one after the other, never on the same old copy. Several
// processes sharing one Sessions store still need the store's own lock.
func (b *Bridge) lockCheckout(id string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	m := &b.stripes[h.Sum32()%uint32(len(b.stripes))]
	m.Lock()
	return m.Unlock
}

// Checkout is one checkout session, the same for UCP, ACP and MCP.
type Checkout struct {
	ID       string     `json:"id"`
	Status   string     `json:"status"` // incomplete, requires_escalation, complete_in_progress, completed, canceled
	Lines    []Line     `json:"lines"`
	Total    int64      `json:"total"`
	Totals   []Total    `json:"totals,omitempty"` // the store's own typed totals (DCP §9.3), when it gives them
	Currency string     `json:"currency"`
	Buyer    Buyer      `json:"buyer"`
	Address  Address    `json:"address"`
	Order    string     `json:"order,omitempty"`
	Pay      string     `json:"pay,omitempty"`
	OrderURL string     `json:"orderUrl,omitempty"` // the store's https page of the order, once it has one
	Who      *oa.Claims `json:"who,omitempty"`      // the buyer after the store's own sign-in
	Merged   bool       `json:"merged,omitempty"`   // the guest cart moved into the buyer's account
	Codes    int        `json:"codes"`              // sign-in codes asked for this checkout (at most MaxCodes)
	Tries    int        `json:"tries,omitempty"`    // code checks tried on this checkout (at most MaxVerifies)
	Contact  string     `json:"contact,omitempty"`  // the email or phone the last code went to
	Form     string     `json:"form"`               // the continue page's form token
	PageKey  string     `json:"pageKey,omitempty"`  // the browser that asked for the code holds it in a cookie (bug 1231)
	Note     string     `json:"note,omitempty"`
	Store    string     `json:"store,omitempty"`    // the store this checkout belongs to: another store's bridge never continues it (bugs 579, 713)
	Theirs   string     `json:"theirs,omitempty"`   // a source's own id of this checkout
	Continue string     `json:"continue,omitempty"` // a source's own page where the buyer finishes
	Polled   time.Time  `json:"polled,omitempty"`   // when the store was last asked how the order stands
	Created  time.Time  `json:"created"`
	Updated  time.Time  `json:"updated"`
}

// Total is one of the store's typed totals (DCP total@1): subtotal, discount, delivery, tax, fee, total, ….
type Total struct {
	Type   string `json:"type"`
	Label  string `json:"label,omitempty"`
	Amount int64  `json:"amount"`
}

// Line is one cart line, as the store counted it.
type Line struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
	Title     string `json:"title"`
	Quantity  int    `json:"quantity"`
	Unit      int64  `json:"unit"`
	Total     int64  `json:"total"`
}

// Buyer is who the outside agent says buys.
type Buyer struct {
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
	Name  string `json:"name,omitempty"`
	First string `json:"first,omitempty"` // the two parts as a face gave them, so they read back the same (bug 787)
	Last  string `json:"last,omitempty"`
}

// Address is where it goes. Region and City are the store's own names when it publishes its places (Form).
type Address struct {
	Line      string            `json:"line,omitempty"`
	City      string            `json:"city,omitempty"`
	Region    string            `json:"region,omitempty"` // province, state, county
	Postcode  string            `json:"postcode,omitempty"`
	Country   string            `json:"country,omitempty"`
	Recipient string            `json:"recipient,omitempty"` // "" takes the buyer's name
	Phone     string            `json:"phone,omitempty"`     // the recipient's; "" takes the buyer's
	Extra     map[string]string `json:"extra,omitempty"`     // the store's own form keys
}

// Want is one line an outside agent asks for.
type Want struct {
	ProductID string `json:"productId"` // a product's id, or «productId:variantId» for one of its variants
	Quantity  int    `json:"quantity"`
}

// MaxCodes is how many sign-in codes one checkout may ask the store to send; MaxCodesPerContact how many one email
// or phone may get through this bridge in an hour, whatever the checkouts (making many checkouts must not flood a
// phone with messages).
const (
	MaxCodes           = 3
	MaxCodesPerContact = 5
	MaxVerifies        = 5 // code checks per checkout, right or wrong
	MaxLines           = 100
	MaxQuantity        = 10_000
)

// Sessions keeps checkouts between requests. A checkout holds the buyer's contact and address: keep it no longer
// than a day.
type Sessions interface {
	Get(ctx context.Context, id string) (*Checkout, bool)
	Put(ctx context.Context, c *Checkout) error
}

// MemorySessions keeps checkouts in this process, for a day.
type MemorySessions struct {
	mu sync.Mutex
	m  map[string]Checkout
}

// stale is a checkout a day after it was last touched, or a week after it began (bug 977: a buyer paying near the
// first day's end keeps the checkout).
func stale(c *Checkout) bool {
	last := c.Updated
	if last.Before(c.Created) {
		last = c.Created
	}
	return time.Since(last) > 24*time.Hour || time.Since(c.Created) > 7*24*time.Hour
}

func (s *MemorySessions) Get(_ context.Context, id string) (*Checkout, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[id]
	if !ok || stale(&c) {
		return nil, false
	}
	return &c, true
}

func (s *MemorySessions) Put(_ context.Context, c *Checkout) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]Checkout{}
	}
	// evict checkouts a day old (Get already refuses them): without this the map grows without bound
	for k, v := range s.m {
		if stale(&v) {
			delete(s.m, k)
		}
	}
	s.m[c.ID] = *c
	return nil
}

// Errors an outside agent sees, by kind.
var (
	ErrNotFound    = errors.New("not found")
	ErrInvalid     = errors.New("invalid")
	ErrUnavailable = errors.New("the store did not answer")
	ErrWrongCode   = errors.New("the store did not accept the code")
	ErrCodeGone    = errors.New("the code expired or was tried too many times")
	ErrNotAllowed  = errors.New("the store does not let this account buy this way")
	ErrCodeWait    = errors.New("the store sent a code a moment ago")
	ErrCodeLimit   = errors.New("the store's daily limit of codes for this phone")
)

// StoreError is the store's own «no» (out of stock, a limit), with its words: Code is DCP's reason code (§6.2),
// Store the store's own key when it gave one (Sefid's store profile's «error»: not_allowed, bad_code, …), Field the
// argument it was about.
type StoreError struct{ Code, Text, Store, Field string }

func (e *StoreError) Error() string { return e.Code + ": " + e.Text }

func (b *Bridge) sessions() Sessions {
	if b.Sessions != nil {
		return b.Sessions
	}
	b.once.Do(func() { b.mem = &MemorySessions{} })
	return b.mem
}

func (b *Bridge) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func newID() string {
	var r [16]byte
	_, _ = rand.Read(r[:])
	return hex.EncodeToString(r[:]) // 32 characters: also the store's guest-cart handle (spec §9.1)
}

// pollEvery is how often, at most, the store is asked how one checkout's order stands (bug 632): PollEvery, 5
// seconds when 0, every time when below 0.
func (b *Bridge) pollEvery() time.Duration {
	if b.PollEvery == 0 {
		return 5 * time.Second
	}
	return b.PollEvery
}

// load is a stored checkout of this bridge's store; another store's checkout is not found (bugs 579, 713).
func (b *Bridge) load(ctx context.Context, id string) (*Checkout, bool) {
	c, ok := b.sessions().Get(ctx, id)
	if !ok || (c.Store != "" && c.Store != b.Store) {
		return nil, false
	}
	return c, true
}

// ContinueURL is where the buyer finishes a checkout.
func (b *Bridge) ContinueURL(id string) string { return b.Base + "/continue/" + id }

// call runs one store tool; a refusal is a *StoreError, a missing site ErrUnavailable.
func (b *Bridge) call(ctx context.Context, tool string, args any, opts oa.CallOptions) (*oa.Envelope, error) {
	t0 := time.Now()
	e, err := b.callStore(ctx, tool, args, opts)
	if b.OnCall != nil {
		b.OnCall(ctx, tool, time.Since(t0), err)
	}
	if b.OnDone != nil {
		d := Done{Tool: tool, Args: args, Took: time.Since(t0), Err: err, Checkout: opts.Guest}
		if e != nil {
			d.Data = e.Data
		}
		b.OnDone(ctx, d)
	}
	return e, err
}

// Done is one finished store call, as OnDone hears it.
type Done struct {
	Tool string
	Args any
	Data json.RawMessage // the store's answer, empty on a failure
	Took time.Duration
	Err  error
	// Checkout is the bridge's own id of the checkout the call was for, when it was for one: a store that hears of its
	// order later names it by this (it is the guest's handle there), so the host can tell which agent brought the sale
	Checkout string
}

func (b *Bridge) callStore(ctx context.Context, tool string, args any, opts oa.CallOptions) (*oa.Envelope, error) {
	site, err := b.Client.Discover(ctx, b.Store)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	res, err := b.Client.Call(ctx, site, tool, args, opts)
	if err != nil {
		var rpc *oa.RPCError
		if errors.As(err, &rpc) && rpc.Code == -32602 {
			return nil, fmt.Errorf("%w: %s", ErrInvalid, rpc.Message)
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if res.ResultType == "input_required" || res.StructuredContent == nil {
		return nil, &StoreError{Code: "input_required", Text: "the store needs more from the buyer"}
	}
	e := res.StructuredContent
	if e.Status == oa.StatusDone {
		if no := storeNo(e.Data); no != nil {
			return e, no
		}
	}
	if e.Status != oa.StatusDone {
		se := &StoreError{Code: e.Status}
		if e.Reason != nil {
			se.Code, se.Text, se.Field = e.Reason.Code, e.Reason.Text, e.Reason.Field
		}
		var d struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(e.Data, &d) == nil {
			se.Store = d.Error
		}
		return e, se
	}
	return e, nil
}

// SiteName is the store's name: Name, or its document's.
func (b *Bridge) SiteName(ctx context.Context) string {
	if b.Name != "" {
		return b.Name
	}
	if b.Source != nil {
		return cmp.Or(b.Source.Name(ctx), "Store")
	}
	if s, err := b.Client.Discover(ctx, b.Store); err == nil && s.Doc.Name != "" {
		return s.Doc.Name
	}
	return "Store"
}

// ───── the catalog ─────

// Money is DCP's money@1.
type Money struct {
	Amount   int64  `json:"amount"` // in the currency's smallest unit
	Currency string `json:"currency"`
	// plain is a price as a store of Sefid's profile writes it, 29.95 with its currency elsewhere, until settle knows of
	// what: rounded at once it told agents that a €29.95 hat costs 30 cents (2026-12-27, the first shop in euros)
	plain   float64
	isPlain bool
}

// Product is DCP's product@1, the part the bridge passes on.
type Product struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	URL        string            `json:"url,omitempty"`
	Image      string            `json:"image,omitempty"`
	Price      Money             `json:"price"`
	SalePrice  *Money            `json:"salePrice,omitempty"`
	InStock    bool              `json:"inStock"`
	Attributes map[string]string `json:"attributes,omitempty"`
	Variants   []Variant         `json:"variants,omitempty"`
	Variations []Variant         `json:"variations,omitempty"` // Sefid's store profile's name for them
	// NeedsVariant: the store does not sell the product by its own id, only one of its variants (a size, a colour)
	NeedsVariant bool `json:"needsVariant,omitempty"`
	// product@1 parts the bridge does not read but passes on as the store wrote them (bugs 656, 697, 734, 508)
	Media     json.RawMessage `json:"media,omitempty"`
	Rating    json.RawMessage `json:"rating,omitempty"`
	UnitPrice json.RawMessage `json:"unitPrice,omitempty"`
	Codes     json.RawMessage `json:"codes,omitempty"`
	Policies  json.RawMessage `json:"policies,omitempty"`
	// asItself: the store adds the product by its own id beside its variants, as DCP stores do; a UCP store sells its
	// variants alone
	asItself bool
}

// Effective is what the buyer pays for one: the sale price when there is one.
func (p Product) Effective() Money {
	if p.SalePrice != nil && p.SalePrice.Amount > 0 && (p.Price.Amount <= 0 || p.SalePrice.Amount < p.Price.Amount) &&
		(p.SalePrice.Currency == "" || p.Price.Currency == "" || strings.EqualFold(p.SalePrice.Currency, p.Price.Currency)) {
		return *p.SalePrice // a «sale» at or above the price is not a sale (bugs 703, 704)
	}
	return p.Price
}

// Search is products.search.
func (b *Bridge) Search(ctx context.Context, q string, limit int) ([]Product, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50 // the most, not the default (bug 4074)
	}
	if b.Source != nil {
		return b.searchTheirs(ctx, q, limit)
	}
	e, err := b.call(ctx, "products.search", map[string]any{"q": q, "limit": limit}, oa.CallOptions{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Products []Product `json:"products"`
		Currency string    `json:"currency"`
	}
	if err := json.Unmarshal(e.Data, &out); err != nil {
		return nil, fmt.Errorf("%w: products.search: %v", ErrUnavailable, err)
	}
	good := out.Products[:0]
	for _, p := range out.Products {
		if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Title) == "" || p.Price.Amount < 0 {
			continue // an entry with no id, no title or a price below zero is not a product (bug 709)
		}
		good = append(good, p)
		if len(good) == limit {
			break // never more than asked (bugs 708, 710)
		}
	}
	return b.priced(ctx, good, out.Currency), nil
}

// Product is products.get; ErrNotFound when the store has no such product.
func (b *Bridge) Product(ctx context.Context, id string) (*Product, error) {
	if b.Source != nil {
		return b.productTheirs(ctx, id)
	}
	e, err := b.call(ctx, "products.get", map[string]any{"id": id}, oa.CallOptions{})
	var se *StoreError
	if errors.As(err, &se) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// product@1 itself, or Sefid's store profile's {"products": [one]}
	var one struct {
		Product
		Products []Product `json:"products"`
		Currency string    `json:"currency"`
	}
	if json.Unmarshal(e.Data, &one) != nil {
		return nil, ErrNotFound
	}
	p := one.Product
	if len(one.Products) > 0 {
		p = one.Products[0]
	}
	if p.ID == "" {
		return nil, ErrNotFound
	}
	ps := b.priced(ctx, []Product{p}, one.Currency)
	return &ps[0], nil
}

// ───── the checkout ─────

// Input is what an outside agent sends to create or change a checkout; nil fields stay as they were.
type Input struct {
	Items   []Want
	Buyer   *Buyer
	Address *Address
	NoLines bool // the face sent an empty line list: «nothing», which a checkout cannot be (bug 1637)
}

// Create makes a checkout: the store's guest cart with these lines, and the buyer and address when given.
func (b *Bridge) Create(ctx context.Context, in Input) (*Checkout, error) {
	if len(in.Items) == 0 {
		return nil, fmt.Errorf("%w: no line items", ErrInvalid)
	}
	now := b.now()
	c := &Checkout{ID: newID(), Status: "incomplete", Form: newID(), Store: b.Store, Created: now, Updated: now}
	return b.apply(ctx, c, in)
}

// Update changes a checkout: new lines replace the cart, a buyer or an address is kept.
func (b *Bridge) Update(ctx context.Context, id string, in Input) (*Checkout, error) {
	defer b.lockCheckout(id)()
	c, ok := b.load(ctx, id)
	if !ok {
		return nil, ErrNotFound
	}
	if c.Status == "complete_in_progress" || c.Status == "completed" || c.Status == "canceled" {
		return nil, fmt.Errorf("%w: the checkout is %s", ErrInvalid, c.Status)
	}
	if in.NoLines {
		// an empty list is never answered with the old cart still in place: the agent cancels to drop everything
		return nil, fmt.Errorf("%w: a checkout needs at least one line; cancel it to drop them all", ErrInvalid)
	}
	return b.apply(ctx, c, in)
}

func (b *Bridge) apply(ctx context.Context, c *Checkout, in Input) (*Checkout, error) {
	if in.Address != nil && in.Address.Country != "" {
		// ISO 3166-1 alpha-2, upper case, before anything is changed: «ir», « IR » and «IR» are one country, and «Iran»
		// is no code (bugs 1263, 1265)
		cc := strings.ToUpper(strings.TrimSpace(in.Address.Country))
		if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
			return nil, fmt.Errorf("%w: country is a two-letter ISO 3166-1 code", ErrInvalid)
		}
		a := *in.Address
		a.Country = cc
		in.Address = &a
	}
	if b.Source != nil {
		return b.applyTheirs(ctx, c, in)
	}
	if len(in.Items) > 0 {
		if err := b.fill(ctx, c, in.Items); err != nil {
			return nil, err
		}
	}
	if in.Buyer != nil {
		if in.Buyer.Email != "" {
			c.Buyer.Email = in.Buyer.Email
		}
		if in.Buyer.Phone != "" {
			c.Buyer.Phone = in.Buyer.Phone
		}
		if in.Buyer.Name != "" {
			c.Buyer.Name, c.Buyer.First, c.Buyer.Last = in.Buyer.Name, in.Buyer.First, in.Buyer.Last
		}
	}
	if in.Address != nil && in.Address.Line != "" {
		// the store's own names for its places when they fit (the buyer's page asks again for what does not)
		c.Address, _ = b.Form(ctx, in.Address.Country).Fit(*in.Address)
	}
	// ready to hand over once the buyer can be reached and the parcel has somewhere to go; the store's own sign-in
	// and pay page come next, on the buyer's side (UCP's and ACP's «requires_escalation»)
	// or at once, when the store gave a page of its own for this very cart: there the buyer says the rest
	if (c.Buyer.Email != "" || c.Buyer.Phone != "") && c.Address.Line != "" || c.Continue != "" && len(c.Lines) > 0 {
		c.Status = "requires_escalation"
	}
	c.Updated = b.now()
	if err := b.sessions().Put(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// fill puts these lines in the store's guest cart (one call when the store takes «items», spec §9.1) and copies
// the cart the store counted.
func (b *Bridge) fill(ctx context.Context, c *Checkout, items []Want) error {
	// check every line before the cart is cleared: a bad line must not empty the buyer's cart
	if len(items) > MaxLines {
		return fmt.Errorf("%w: at most %d lines", ErrInvalid, MaxLines) // bug 645
	}
	for _, w := range items {
		if w.ProductID == "" || w.Quantity <= 0 || w.Quantity > MaxQuantity || len(w.ProductID) > 200 {
			return fmt.Errorf("%w: a line needs an id and a quantity from 1 to %d", ErrInvalid, MaxQuantity)
		}
	}
	opts := oa.CallOptions{Guest: c.ID}
	if c.Who != nil && c.Merged { // signed in but not yet merged: the lines are still in the guest cart
		opts = oa.CallOptions{Identity: c.Who}
	}
	if _, err := b.call(ctx, "cart.clear", nil, opts); err != nil {
		return err
	}
	var lines []map[string]any
	sefid := b.sefidStore(ctx)
	for _, w := range items {
		line := map[string]any{"productId": w.ProductID, "quantity": w.Quantity}
		if pid, vid, ok := strings.Cut(w.ProductID, ":"); ok && pid != "" && vid != "" {
			// a variant as the UCP face names it (ucpProduct): the store's own field for it
			line["productId"] = pid
			if sefid {
				line["variationId"] = vid
			} else {
				line["variantId"] = vid
			}
		}
		lines = append(lines, line)
	}
	var e *oa.Envelope
	var err error
	if len(lines) > 1 && b.takesItems(ctx) {
		e, err = b.call(ctx, "cart.add", map[string]any{"items": lines}, opts)
	} else {
		// spec §9.1: «an agent MUST NOT send items to one that does not» declare it; one line a call
		for _, l := range lines {
			if e, err = b.call(ctx, "cart.add", l, opts); err != nil {
				break
			}
		}
	}
	if err != nil {
		// the cart was cleared and the new lines did not all go in: the old lines go back as far as the store takes
		// them, and the checkout shows the cart as it now is, never the old total over another cart (bug 1745)
		for _, l := range c.Lines {
			_, _ = b.call(ctx, "cart.add", b.lineArgs(Want{ProductID: l.ProductID, Quantity: l.Quantity}, sefid), opts)
		}
		if g, gerr := b.call(ctx, "cart.get", nil, opts); gerr == nil && b.takeCart(c, g.Data) == nil {
			c.Updated = b.now()
			_ = b.sessions().Put(ctx, c)
		}
		return err
	}
	return b.takeCart(c, e.Data)
}

// takeCart is copyCart, and the store's own page for this cart when it gives one: a page of the store's own host alone.
func (b *Bridge) takeCart(c *Checkout, data json.RawMessage) error {
	if err := copyCart(c, data); err != nil {
		return err
	}
	if c.Continue != "" && (!httpsPage(c.Continue) || !sameHouse(hostOf(c.Continue), hostOf(b.Store))) {
		c.Continue = ""
	}
	return nil
}

// sameHouse says whether two hosts are one store's: the same, or one with «www.» or another name of its own before it.
func sameHouse(a, b string) bool {
	a, b = strings.TrimPrefix(a, "www."), strings.TrimPrefix(b, "www.")
	return a != "" && b != "" && (a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a))
}

// lineArgs is one cart.add line in the store's own words.
func (b *Bridge) lineArgs(w Want, sefid bool) map[string]any {
	line := map[string]any{"productId": w.ProductID, "quantity": w.Quantity}
	if pid, vid, ok := strings.Cut(w.ProductID, ":"); ok && pid != "" && vid != "" {
		line["productId"] = pid
		if sefid {
			line["variationId"] = vid
		} else {
			line["variantId"] = vid
		}
	}
	return line
}

// takesItems says whether the store's cart.add declares «items» in its inputSchema (asked once an hour).
func (b *Bridge) takesItems(ctx context.Context) bool {
	for _, t := range b.toolDefs(ctx) {
		if t.Name != "cart.add" {
			continue
		}
		var sc struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(t.InputSchema, &sc)
		_, ok := sc.Properties["items"]
		return ok
	}
	return false
}

func copyCart(c *Checkout, data json.RawMessage) error {
	var cart struct {
		Lines []struct {
			LineID    string `json:"lineId"`
			ProductID string `json:"productId"`
			VariantID string `json:"variantId"`   // cart@1
			Variation string `json:"variationId"` // Sefid's store profile
			Title     string `json:"title"`
			Name      string `json:"name"` // Sefid's store profile
			Quantity  int    `json:"quantity"`
			Price     Money  `json:"price"`
			Total     Money  `json:"total"`
		} `json:"lines"`
		Total    Money   `json:"total"`
		Totals   []Total `json:"totals"`
		Currency string  `json:"currency"` // Sefid's store profile keeps it here
		Continue string  `json:"continue"` // the store's own page where a guest finishes this cart
	}
	if err := json.Unmarshal(data, &cart); err != nil {
		return fmt.Errorf("%w: the cart is not cart@1", ErrUnavailable)
	}
	cur := cmp.Or(cart.Total.Currency, cart.Currency)
	cart.Total.settle(cur)
	for i := range cart.Lines {
		cart.Lines[i].Price.settle(cur)
		cart.Lines[i].Total.settle(cur)
	}
	// a new slice: c may share its Lines with the stored checkout (MemorySessions copies shallowly)
	c.Lines = make([]Line, 0, len(cart.Lines))
	for _, l := range cart.Lines {
		title := l.Title
		if title == "" {
			title = l.Name
		}
		pid := l.ProductID
		if v := cmp.Or(l.VariantID, l.Variation); v != "" && v != "0" && !strings.Contains(pid, ":") {
			pid += ":" + v // the variant stays named the way a Want names it, so rebuilding the cart keeps it (bug 14)
		}
		c.Lines = append(c.Lines, Line{ID: l.LineID, ProductID: pid, Title: title, Quantity: l.Quantity, Unit: l.Price.Amount, Total: l.Total.Amount})
	}
	c.Total, c.Currency, c.Totals, c.Continue = cart.Total.Amount, cur, cart.Totals, cart.Continue
	return nil
}

// Get gives a checkout; once an order was made, the store is asked how it stands (paid is «completed»).
func (b *Bridge) Get(ctx context.Context, id string) (*Checkout, error) {
	c, ok := b.load(ctx, id)
	if !ok {
		return nil, ErrNotFound
	}
	if b.Source != nil {
		return b.getTheirs(ctx, c)
	}
	if c.Status != "complete_in_progress" || c.Order == "" || c.Who == nil || b.now().Sub(c.Polled) < b.pollEvery() {
		return c, nil
	}
	// the answer is written under the checkout's lock, on what is stored then: a slow poll never puts back an older
	// checkout over a newer one (bug 631)
	defer b.lockCheckout(id)()
	if c, ok = b.load(ctx, id); !ok {
		return nil, ErrNotFound
	}
	if c.Status != "complete_in_progress" {
		return c, nil
	}
	c.Polled = b.now()
	if e, err := b.call(ctx, "orders.get", map[string]any{"id": c.Order}, oa.CallOptions{Identity: c.Who}); err == nil {
		type order struct {
			ID        flexID `json:"id"`
			Number    flexID `json:"number"`
			OrderID   flexID `json:"orderId"`
			Status    string `json:"status"`
			Permalink string `json:"permalink"`
		}
		var o struct {
			order
			Orders []order `json:"orders"`
		}
		_ = json.Unmarshal(e.Data, &o)
		if len(o.Orders) > 0 {
			found := false
			for _, x := range o.Orders { // the order this checkout made, never just the first listed (bug 688)
				if string(x.ID) == c.Order || string(x.Number) == c.Order || string(x.OrderID) == c.Order {
					o.order, found = x, true
					break
				}
			}
			if !found {
				o.order = order{}
			}
		}
		if u, perr := url.Parse(o.Permalink); perr == nil && u.Scheme == "https" && u.Host != "" {
			c.OrderURL = o.Permalink // the buyer's own order page, for the agent to hand on (bug 46)
		}
		switch {
		case paid(o.Status):
			c.Status, c.Updated = "completed", b.now()
		case failed(o.Status):
			c.Status, c.Updated = "canceled", b.now() // a failed, canceled or expired payment is not «in progress» forever (bug 687)
		}
	}
	_ = b.sessions().Put(ctx, c)
	return c, nil
}

// paid says whether an order@1 status means the money arrived (WooCommerce's and most shops' words).
func paid(s string) bool {
	switch strings.ToLower(s) {
	case "paid", "processing", "completed", "complete", "shipped", "delivered":
		return true
	}
	return false
}

// completeWith applies the buyer and the address a complete call carries (UCP and ACP let it carry them) before the
// checkout is completed; lines are never changed by a complete.
func (b *Bridge) completeWith(ctx context.Context, id string, in Input) error {
	if in.Buyer == nil && in.Address == nil {
		return nil
	}
	if c, ok := b.load(ctx, id); !ok || (c.Status != "incomplete" && c.Status != "requires_escalation") {
		return nil // a placed or closed checkout: Complete answers how it stands
	}
	in.Items = nil
	_, err := b.Update(ctx, id, in)
	return err
}

// failed says whether an order@1 status means the order will not be paid.
func failed(s string) bool {
	switch strings.ToLower(s) {
	case "failed", "cancelled", "canceled", "expired", "refunded", "voided":
		return true
	}
	return false
}

// flexID reads an id the store wrote as a string or as a number (bug 666).
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return nil // neither: no id
	}
	*f = flexID(n.String())
	return nil
}

// Complete is what an outside agent calls to place the order. The bridge cannot pay for the buyer (DCP never lets
// an agent pay): the checkout stays «requires_escalation» and the continue_url is where the buyer finishes.
func (b *Bridge) Complete(ctx context.Context, id string) (*Checkout, error) {
	c, err := b.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Status == "incomplete" && c.Continue == "" { // a source's own page takes what is still missing
		return nil, fmt.Errorf("%w: give the buyer's email or phone and the address first", ErrInvalid)
	}
	if c.Status == "canceled" {
		return nil, fmt.Errorf("%w: the checkout is canceled", ErrInvalid) // bug 38: never a 200 for a canceled one
	}
	return c, nil
}

// Cancel empties the store's cart for this checkout.
func (b *Bridge) Cancel(ctx context.Context, id string) (*Checkout, error) {
	defer b.lockCheckout(id)()
	c, ok := b.load(ctx, id)
	if !ok {
		return nil, ErrNotFound
	}
	if c.Status == "completed" {
		return nil, fmt.Errorf("%w: the order is already paid", ErrInvalid)
	}
	if c.Status == "complete_in_progress" {
		// the store holds an order with a live pay link; emptying the cart and saying «canceled» would hide a payment
		// that can still come (bugs 831, 832)
		return nil, fmt.Errorf("%w: the order is placed; the buyer pays it or the store cancels it", ErrInvalid)
	}
	if b.Source != nil {
		return b.cancelTheirs(ctx, c)
	}
	opts := oa.CallOptions{Guest: c.ID}
	if c.Who != nil && c.Merged { // signed in but not yet merged: the lines are still in the guest cart
		opts = oa.CallOptions{Identity: c.Who}
	}
	if _, err := b.call(ctx, "cart.clear", nil, opts); err != nil {
		return nil, err // the store still holds the lines: the checkout is not canceled (bug 570)
	}
	c.Status, c.Updated = "canceled", b.now()
	// nothing the buyer gave stays on a canceled checkout (bug 577)
	c.Buyer, c.Address, c.Contact, c.Who, c.Note = Buyer{}, Address{}, "", nil, ""
	return c, b.sessions().Put(ctx, c)
}

// ───── the buyer's side: the store's own sign-in, the address, the pay link ─────

// SendCode asks the store to send the buyer its sign-in code; it gives how many digits the code has.
func (b *Bridge) SendCode(ctx context.Context, c *Checkout, contact string) (int, error) {
	if c.Codes >= MaxCodes {
		return 0, fmt.Errorf("%w: too many codes for this checkout", ErrInvalid)
	}
	args := contactArgs(contact)
	if args == nil {
		return 0, fmt.Errorf("%w: an email or a phone number", ErrInvalid)
	}
	if _, email := args["email"]; email && b.sefidStore(ctx) {
		return 0, fmt.Errorf("%w: this store signs in by phone", ErrInvalid)
	}
	if !b.allowCode(contactKey(contact)) {
		return 0, fmt.Errorf("%w: too many codes for this contact in an hour", ErrInvalid)
	}
	c.Codes++
	_ = b.sessions().Put(ctx, c)
	e, err := b.call(ctx, "signin.start", args, oa.CallOptions{})
	var se *StoreError
	if errors.As(err, &se) {
		c.Codes-- // the store sent nothing: neither count keeps it (bug 1219)
		b.refundCode(contactKey(contact))
		_ = b.sessions().Put(ctx, c)
		return 0, startError(se)
	}
	if err != nil {
		return 0, err
	}
	var d struct {
		Digits int `json:"digits"`
	}
	_ = json.Unmarshal(e.Data, &d)
	c.Contact = strings.TrimSpace(contact)
	if strings.Contains(c.Contact, "@") {
		c.Buyer.Email = c.Contact
	} else {
		c.Buyer.Phone = c.Contact
	}
	return d.Digits, b.sessions().Put(ctx, c)
}

// contactKey is one person's key for the code limit: an email in lower case, a phone by its last 10 digits (so
// 0912… and +98 912… are the same phone).
func contactKey(contact string) string {
	contact = latinDigits(strings.ToLower(strings.TrimSpace(contact)))
	if strings.Contains(contact, "@") {
		return hashKey(contact)
	}
	var d []byte
	for i := 0; i < len(contact); i++ {
		if contact[i] >= '0' && contact[i] <= '9' {
			d = append(d, contact[i])
		}
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return hashKey("tel:" + string(d))
}

// allowCode counts a code for this contact and says whether it may go (MaxCodesPerContact in an hour).
func (b *Bridge) allowCode(contact string) bool {
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sent == nil {
		b.sent = map[string][]time.Time{}
	}
	recent := b.sent[contact][:0]
	for _, at := range b.sent[contact] {
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}
	if len(recent) >= MaxCodesPerContact {
		b.sent[contact] = recent
		return false
	}
	b.sent[contact] = append(recent, now)
	if len(b.sent) > 50_000 { // a cap: forget contacts whose hour has passed
		for k, v := range b.sent {
			if len(v) == 0 || now.Sub(v[len(v)-1]) >= time.Hour {
				delete(b.sent, k)
			}
		}
	}
	return true
}

// refundCode takes back the last code counted for this contact, when the store sent none.
func (b *Bridge) refundCode(contact string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v := b.sent[contact]; len(v) > 0 {
		b.sent[contact] = v[:len(v)-1]
	}
}

func contactArgs(contact string) map[string]any {
	contact = latinDigits(strings.TrimSpace(contact)) // Persian and Arabic digits from the Persian page
	switch {
	case strings.Contains(contact, "@"):
		if emailOK(contact) {
			return map[string]any{"email": contact}
		}
	case len(contact) <= 24 && strings.Trim(contact, "+0123456789 -().") == "" && strings.LastIndex(contact, "+") <= 0:
		// (555) 123-4567 and 021.1234.5678 are how people write numbers (bugs 3247, 3249)
		phone := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(contact)
		if n := len(strings.TrimPrefix(phone, "+")); n >= 7 && n <= 15 { // E.164: 7 to 15 digits (bug 598)
			return map[string]any{"phone": phone}
		}
	}
	return nil
}

// emailOK is one address: one @, something on both sides, a dot in the domain, no space or control character
// (a CR or LF would end up in a mail header, bug 596).
func emailOK(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	if !ok || len(s) > 254 || local == "" || len(local) > 64 || strings.Contains(domain, "@") ||
		!strings.Contains(strings.Trim(domain, "."), ".") || strings.Contains(domain, "..") {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || r == '<' || r == '>' || r == ',' || r == ';' || r == '"' {
			return false
		}
	}
	return true
}

// Finish checks the code with the store and then places the order (Verify, then Place); it gives the store's pay
// link.
func (b *Bridge) Finish(ctx context.Context, c *Checkout, code string) (string, error) {
	if err := b.Verify(ctx, c, code); err != nil {
		return "", err
	}
	return b.Place(ctx, c)
}

// Verify checks the code with the store; the buyer stays signed in on this checkout from then on, so an address
// the store refuses afterwards is fixed without a new code. A refusal says why, in the store's own key: a wrong
// code, a spent or expired one, or an account the store does not let buy this way.
func (b *Bridge) Verify(ctx context.Context, c *Checkout, code string) error {
	args := contactArgs(c.Contact)
	if args == nil {
		return fmt.Errorf("%w: ask for a code first", ErrInvalid)
	}
	// the bridge's own count of guesses for this checkout: the store's too_many_tries is not the only limit
	if c.Tries >= MaxVerifies {
		return fmt.Errorf("%w: too many tries on this checkout", ErrCodeGone)
	}
	c.Tries++
	_ = b.sessions().Put(ctx, c)
	args["code"] = codeDigits(code)
	e, err := b.call(ctx, "signin.verify", args, oa.CallOptions{})
	var se *StoreError
	if errors.As(err, &se) {
		return codeError(se)
	}
	if err != nil {
		return err
	}
	var who oa.Claims
	_ = json.Unmarshal(e.Data, &who)
	// Sefid's store profile answers {"ok": true, "identity": {"externalId"?, "phone"?, …}}
	var wrapped struct {
		Identity struct {
			ExternalID string `json:"externalId"`
			ID         string `json:"id"`
			Phone      string `json:"phone"`
			Email      string `json:"email"`
		} `json:"identity"`
	}
	if json.Unmarshal(e.Data, &wrapped) == nil {
		if who.Sub == "" {
			who.Sub = wrapped.Identity.ExternalID
			if who.Sub == "" {
				who.Sub = wrapped.Identity.ID
			}
		}
		if who.Phone == "" {
			who.Phone = wrapped.Identity.Phone
		}
		if who.Email == "" {
			who.Email = wrapped.Identity.Email
		}
	}
	if who.Sub == "" && who.Phone == "" && who.Email == "" {
		if p, ok := args["phone"].(string); ok {
			who.Phone = p
		} else if m, ok := args["email"].(string); ok {
			who.Email = m
		}
	}
	who.Via = "business"
	c.Who, c.Updated = &who, b.now()
	return b.sessions().Put(ctx, c)
}

// codeError reads the store's «no» to a code. Sefid's store profile names it (not_allowed, expired_code,
// too_many_tries, bad_code); a store that does not is read as a wrong code.
func codeError(se *StoreError) error {
	switch se.Store {
	case "not_allowed":
		return fmt.Errorf("%w: %s", ErrNotAllowed, se.Text)
	case "expired_code", "too_many_tries", "code_expired":
		return fmt.Errorf("%w: %s", ErrCodeGone, se.Text)
	}
	return fmt.Errorf("%w: %s", ErrWrongCode, se.Text)
}

// startError reads the store's «no» to sending a code.
func startError(se *StoreError) error {
	switch se.Store {
	case "cooldown":
		return fmt.Errorf("%w: %s", ErrCodeWait, se.Text)
	case "daily_limit":
		return fmt.Errorf("%w: %s", ErrCodeLimit, se.Text)
	case "bad_phone":
		return fmt.Errorf("%w: %s", ErrInvalid, se.Text)
	case "not_allowed":
		return fmt.Errorf("%w: %s", ErrNotAllowed, se.Text)
	}
	if se.Code == "busy" {
		return fmt.Errorf("%w: %s", ErrUnavailable, se.Text)
	}
	return se
}

// Place moves the guest cart to the signed-in buyer (once), saves the address and starts the store's checkout; it
// gives the store's pay link. The address goes in the store's own form (Form): its places by their ids or names.
func (b *Bridge) Place(ctx context.Context, c *Checkout) (string, error) {
	if c.Who == nil {
		return "", fmt.Errorf("%w: sign in first", ErrInvalid)
	}
	if c.Status == "canceled" || c.Status == "completed" {
		// a canceled checkout is final: its page cannot place an order again (bug 9)
		return "", fmt.Errorf("%w: the checkout is %s", ErrInvalid, c.Status)
	}
	if c.Pay != "" && c.Status == "complete_in_progress" {
		return c.Pay, nil
	}
	who := *c.Who
	me := oa.CallOptions{Identity: &who}
	if !c.Merged {
		if _, err := b.call(ctx, "cart.merge", map[string]any{"guest": c.ID}, me); err != nil {
			return "", err
		}
		c.Merged = true
		_ = b.sessions().Put(ctx, c)
	}
	form := b.Form(ctx, c.Address.Country)
	a, problem := form.Fit(c.Address)
	if problem != nil {
		return "", &AddressError{Problem: *problem}
	}
	c.Address = a
	sent := form.sendable(a)
	if sent["recipient"] == "" && c.Buyer.Name != "" {
		sent["recipient"] = c.Buyer.Name
	}
	if sent["phone"] == "" && c.Buyer.Phone != "" {
		sent["phone"] = c.Buyer.Phone
	}
	if a.Country != "" {
		sent["country"] = a.Country
	}
	if a.Postcode != "" && sent["postcode"] == "" {
		sent["postcode"] = a.Postcode
	}
	var addArgs any
	if b.sefidStore(ctx) {
		// Sefid's store profile: {"fields": {"region"?, "city", "address", "postcode"?, "recipient"?, "phone"?, "country"?}}
		f := map[string]any{}
		for k, v := range sent {
			if k == "line" {
				k = "address"
			}
			f[k] = v
		}
		addArgs = map[string]any{"fields": f}
	} else {
		m := map[string]any{}
		for k, v := range sent {
			m[k] = v
		}
		addArgs = m
	}
	// DCP §13.2 (decision 0256): an address is saved only with a key; the same checkout and the same address give the
	// same key, so a retry saves it once, and a corrected address is a new one
	addOpts := me
	ab, _ := json.Marshal(addArgs)
	sum := sha256.Sum256(append([]byte(c.ID+"\x00address\x00"), ab...))
	addOpts.IdempotencyKey = hex.EncodeToString(sum[:16])
	e, err := b.call(ctx, "addresses.add", addArgs, addOpts)
	var se *StoreError
	if errors.As(err, &se) {
		return "", &AddressError{Store: se}
	}
	if err != nil {
		return "", err
	}
	var list struct {
		Addresses []struct {
			ID      string `json:"id"`
			Line    string `json:"line"`
			Address string `json:"address"` // Sefid's store profile
		} `json:"addresses"`
		Added string `json:"added"` // the new address's id, when the store says it (address-list@1, bug 57)
	}
	_ = json.Unmarshal(e.Data, &list)
	addrID := list.Added
	for _, x := range list.Addresses {
		if addrID != "" {
			break
		}
		if x.Line == a.Line || x.Address == a.Line {
			addrID = x.ID
		}
	}
	if addrID == "" && len(list.Addresses) > 0 {
		addrID = list.Addresses[len(list.Addresses)-1].ID
	}
	if addrID == "" {
		return "", fmt.Errorf("%w: the store kept no address", ErrUnavailable)
	}
	start := map[string]any{"addressId": addrID}
	if b.sefidStore(ctx) {
		start["sefidConversation"] = "dcp-bridge-" + c.ID // the store's own record of where the order came from
	}
	// the key is this checkout with this address: a retry is the same call, a corrected address is a new one, so a
	// refusal kept under the key never blocks the fixed order (bugs 717, 984)
	e, err = b.call(ctx, "checkout.start", start, oa.CallOptions{Identity: &who, IdempotencyKey: c.ID + "." + addrID})
	if err != nil {
		return "", err
	}
	// order@1 with a pay link, or Sefid's store profile's {"orderId", "total", "currency", "payUrl"}
	var order struct {
		ID       string  `json:"id"`
		OrderID  string  `json:"orderId"`
		Total    Money   `json:"total"`
		Currency string  `json:"currency"`
		PayURL   string  `json:"payUrl"`
		Totals   []Total `json:"totals"`
		Links    []struct {
			URL  string `json:"url"`
			Kind string `json:"kind"`
		} `json:"links"`
	}
	_ = json.Unmarshal(e.Data, &order)
	if order.ID == "" {
		order.ID = order.OrderID
	}
	for _, l := range order.Links {
		if l.Kind == "pay" && strings.HasPrefix(l.URL, "https://") {
			c.Pay = l.URL
		}
	}
	if c.Pay == "" && strings.HasPrefix(order.PayURL, "https://") {
		c.Pay = order.PayURL
	}
	if c.Pay == "" {
		return "", fmt.Errorf("%w: the store gave no pay link", ErrUnavailable)
	}
	c.Order, c.Status, c.Updated = order.ID, "complete_in_progress", b.now()
	if order.Total.Amount > 0 {
		c.Total = order.Total.Amount // the store's own total, shipping included
	}
	if len(order.Totals) > 0 {
		c.Totals = order.Totals
	}
	return c.Pay, b.sessions().Put(ctx, c)
}

// AddressError is an address that does not fit: against the store's form (Problem) before it is sent, or the
// store's own «no» to it (Store).
type AddressError struct {
	Problem Problem
	Store   *StoreError
}

func (e *AddressError) Error() string {
	if e.Store != nil {
		return "the store refused the address: " + e.Store.Error()
	}
	return "the address's " + e.Problem.Field.Key + " is " + e.Problem.Kind
}

func (e *AddressError) Unwrap() error { return ErrInvalid }

// statusOf maps an error to an HTTP status for the REST faces.
func statusOf(err error) int {
	var se *StoreError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound
	case errors.As(err, &se) && se.Code == "busy":
		return http.StatusServiceUnavailable // the store is busy for a moment: a retry may work (bug 562)
	case errors.Is(err, ErrInvalid), errors.As(err, &se):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusBadGateway
	}
}

// codeDigits reads a code as people type, say or paste it: any script's digits (Persian, Arabic, Devanagari,
// fullwidth) become 0 to 9, and the spaces, dashes and dots between groups go (bugs 585, 586).
func codeDigits(code string) string {
	var out strings.Builder
	for _, r := range latinDigits(code) {
		switch {
		case r >= '0' && r <= '9':
			out.WriteRune(r)
		case unicode.IsDigit(r):
			out.WriteRune('0' + digitValue(r))
		case unicode.IsSpace(r) || r == '-' || r == '.' || r == '\u2010' || r == '\u2011' || r == '\u2013' || r == '\u2212':
		default:
			out.WriteRune(r) // a letter stays: the store says the code is wrong
		}
	}
	return out.String()
}

// digitValue is a decimal digit's value: Unicode puts every script's 0 to 9 in a run of ten.
func digitValue(r rune) rune {
	z := r
	for z > 0 && unicode.IsDigit(z-1) && r-z < 9 {
		z--
	}
	return r - z
}

// hashKey keeps a contact in the code counter as a hash: the counter holds no email or phone (bug 1090).
func hashKey(k string) string {
	h := sha256.Sum256([]byte("dcp-bridge-contact\x00" + k))
	return hex.EncodeToString(h[:16])
}
