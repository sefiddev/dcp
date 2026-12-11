// The one store every protocol in the benchmark talks to: the same catalog, the same carts, checkouts and orders,
// the same Go code. A protocol's server only translates its own wire format to these calls, so any difference in
// the numbers comes from the protocol, not from the store.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

type Product struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       int64  `json:"price"` // minor units
	Currency    string `json:"currency"`
	Stock       int    `json:"stock"`
}

type Line struct {
	ID        string `json:"id"`
	ProductID string `json:"product_id"`
	Title     string `json:"title"`
	Quantity  int    `json:"quantity"`
	Unit      int64  `json:"unit"`
}

type Checkout struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Lines    []Line `json:"lines"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Address  string `json:"address,omitempty"`
	Shipping int64  `json:"shipping"`
	Total    int64  `json:"total"`
	OrderID  string `json:"order_id,omitempty"`
}

type Order struct {
	ID         string `json:"id"`
	CheckoutID string `json:"checkout_id"`
	Status     string `json:"status"`
	Lines      []Line `json:"lines"`
	Total      int64  `json:"total"`
}

type Store struct {
	products  []Product
	byID      map[string]*Product
	mu        sync.Mutex
	checkouts map[string]*Checkout
	orders    map[string]*Order
	seq       atomic.Int64
}

var words = []string{"guitar", "violin", "piano", "drum", "flute", "cable", "stand", "case", "string", "pedal", "amp", "mic", "book", "lamp", "chair", "desk", "mug", "shirt", "shoe", "bag"}
var adjs = []string{"black", "classic", "steel", "wood", "travel", "pro", "mini", "studio", "golden", "vintage"}

// Catalog makes the same 1,000 products on every machine (a fixed seed), so anyone can rebuild the data.
func Catalog(n int) []Product {
	r := rand.New(rand.NewPCG(2026, 12))
	out := make([]Product, n)
	for i := range out {
		w, a := words[r.IntN(len(words))], adjs[r.IntN(len(adjs))]
		out[i] = Product{
			ID:          fmt.Sprintf("p%04d", i+1),
			Title:       fmt.Sprintf("%s %s %d", a, w, i+1),
			Description: fmt.Sprintf("A %s %s for everyday use. Item %d of the benchmark catalog.", a, w, i+1),
			Price:       int64(500 + r.IntN(49500)),
			Currency:    "EUR",
			Stock:       r.IntN(50),
		}
	}
	return out
}

func NewStore(n int) *Store {
	s := &Store{products: Catalog(n), byID: map[string]*Product{}, checkouts: map[string]*Checkout{}, orders: map[string]*Order{}}
	for i := range s.products {
		s.byID[s.products[i].ID] = &s.products[i]
	}
	return s
}

func (s *Store) WriteCatalog(path string) error {
	b, err := json.MarshalIndent(s.products, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func (s *Store) Search(q string, limit int) []Product {
	q = strings.ToLower(q)
	out := []Product{}
	for _, p := range s.products {
		if strings.Contains(p.Title, q) {
			out = append(out, p)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

func (s *Store) Get(id string) (Product, bool) {
	p, ok := s.byID[id]
	if !ok {
		return Product{}, false
	}
	return *p, true
}

func (s *Store) id(prefix string) string { return fmt.Sprintf("%s_%d", prefix, s.seq.Add(1)) }

type Want struct {
	ProductID string
	Quantity  int
}

func (s *Store) CreateCheckout(items []Want) (*Checkout, error) {
	c := &Checkout{ID: s.id("chk"), Status: "incomplete"}
	for _, it := range items {
		p, ok := s.Get(it.ProductID)
		if !ok {
			return nil, fmt.Errorf("unknown product %q", it.ProductID)
		}
		c.Lines = append(c.Lines, Line{ID: s.id("li"), ProductID: p.ID, Title: p.Title, Quantity: it.Quantity, Unit: p.Price})
	}
	c.recount()
	s.mu.Lock()
	s.checkouts[c.ID] = c
	s.mu.Unlock()
	return c.copy(), nil
}

func (c *Checkout) recount() {
	c.Total = c.Shipping
	for _, l := range c.Lines {
		c.Total += l.Unit * int64(l.Quantity)
	}
}

func (c *Checkout) copy() *Checkout { d := *c; d.Lines = append([]Line(nil), c.Lines...); return &d }

// Checkouts is how many checkouts the store holds (the capability tests count a replayed call by it).
func (s *Store) Checkouts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.checkouts)
}

func (s *Store) GetCheckout(id string) (*Checkout, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.checkouts[id]
	if !ok {
		return nil, false
	}
	return c.copy(), true
}

func (s *Store) UpdateCheckout(id, email, name, address string) (*Checkout, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.checkouts[id]
	if !ok {
		return nil, fmt.Errorf("unknown checkout")
	}
	c.Email, c.Name, c.Address, c.Shipping = email, name, address, 490
	c.Status = "ready_for_complete"
	c.recount()
	return c.copy(), nil
}

// Complete takes a test payment token and places the order (no money moves; every protocol gets the same rule).
func (s *Store) Complete(id, token string) (*Checkout, *Order, error) {
	if !strings.HasPrefix(token, "tok_test_") {
		return nil, nil, fmt.Errorf("not a test token")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.checkouts[id]
	if !ok {
		return nil, nil, fmt.Errorf("unknown checkout")
	}
	o := &Order{ID: s.id("ord"), CheckoutID: c.ID, Status: "confirmed", Lines: c.Lines, Total: c.Total}
	c.Status, c.OrderID = "completed", o.ID
	s.orders[o.ID] = o
	oc := *o
	return c.copy(), &oc, nil
}

func (s *Store) GetOrder(id string) (*Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, false
	}
	oc := *o
	return &oc, true
}
