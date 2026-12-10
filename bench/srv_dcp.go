// DCP 1.0 (spec ../spec/dcp-1.0.md; published as the Open Action draft on 2026-12-08) over the shared store,
// with the commerce profile's own tools (§9.1): products.get, cart.add, checkout.start, orders.get. Every private
// call is sealed in a hybrid post-quantum session (ML-KEM-768 + X25519, ML-DSA-65 + Ed25519) and carries the
// customer's identity signed by the agent, as in production. The agent side is a DCP endpoint too (§3.1, two ways):
// the store calls its orders.update tool, sealed the same way, which is the «store tells the agent» row.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

type dcpWorld struct {
	st       *Store
	business *oa.Server
	agent    *oa.Server
	bizID    *oacrypto.Identity
	agentID  *oacrypto.Identity
	mu       sync.Mutex
	carts    map[string][]Want // by customer
	received chan string       // order ids the agent endpoint got from the store
}

func newDCP(st *Store, origin, agentOrigin, rev string) *dcpWorld {
	d := &dcpWorld{st: st, carts: map[string][]Want{}, received: make(chan string, 4096)}
	// fixed bench-only seeds, so the store process and the harness (the agent) hold the same keys without a channel
	d.bizID, _ = oacrypto.IdentityFromSeed(seed("dcp-business-sign", 64))
	bizKEM, _ := oacrypto.KEMKeyFromSeed(seed("dcp-business-kem", 96))
	d.agentID, _ = oacrypto.IdentityFromSeed(seed("dcp-agent-sign", 64))
	agentKEM, _ := oacrypto.KEMKeyFromSeed(seed("dcp-agent-kem", 96))
	agentDoc := agentOrigin + oa.WellKnown
	bizDoc := origin + oa.WellKnown
	who := func(c *oa.Call) string {
		if c.Identity != nil {
			return c.Identity.Phone
		}
		return c.Guest
	}
	d.business = &oa.Server{
		Doc:      oa.Document{Name: "Bench store", Endpoint: origin + "/dcp", Profiles: []string{oa.CommerceProfile}},
		Host:     hostOf(origin),
		Identity: d.bizID, KEMs: map[string]*oacrypto.KEMKey{"k1": bizKEM}, SignKID: "s1",
		Agents:   oa.StaticAgents{agentDoc: {Sign: d.agentID.Public(), PQ: "required", Hybrid: true}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Path: "/dcp", Legacy: rev,
		Tools: []oa.Tool{
			{Def: oa.ToolDef{Name: "cart.clear"}, Meta: oa.ToolMeta{Confirm: "none"},
				Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
					d.mu.Lock()
					delete(d.carts, who(c))
					d.mu.Unlock()
					return oa.Answer(oa.Done("cart@1", map[string]any{"lines": 0})), nil
				}},
			{Def: oa.ToolDef{Name: "products.get"}, Meta: oa.ToolMeta{Public: true, Read: true, Out: "product@1"},
				Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
					var a struct {
						ID string `json:"id"`
					}
					_ = json.Unmarshal(c.Args, &a)
					p, ok := st.Get(a.ID)
					if !ok {
						return oa.Answer(oa.Refused(oa.ReasonUnavailable, "No such product.")), nil
					}
					return oa.Answer(oa.Done("product@1", p)), nil
				}},
			{Def: oa.ToolDef{Name: "cart.add"}, Meta: oa.ToolMeta{Confirm: "none"},
				Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
					type line struct {
						ProductID string `json:"productId"`
						Quantity  int    `json:"quantity"`
					}
					var a struct {
						line
						Items []line `json:"items"` // §9.1: several lines in one call
					}
					_ = json.Unmarshal(c.Args, &a)
					if len(a.Items) == 0 {
						a.Items = []line{a.line}
					}
					d.mu.Lock()
					for _, l := range a.Items {
						d.carts[who(c)] = append(d.carts[who(c)], Want{l.ProductID, l.Quantity})
					}
					n := len(d.carts[who(c)])
					d.mu.Unlock()
					return oa.Answer(oa.Done("cart@1", map[string]any{"lines": n})), nil
				}},
			{Def: oa.ToolDef{Name: "checkout.start"}, Meta: oa.ToolMeta{Signin: "yes", Confirm: "yes"},
				Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
					var a struct {
						AddressID string `json:"addressId"`
					}
					_ = json.Unmarshal(c.Args, &a)
					d.mu.Lock()
					items := d.carts[who(c)]
					delete(d.carts, who(c))
					d.mu.Unlock()
					ck, err := st.CreateCheckout(items)
					if err != nil {
						return oa.Answer(oa.Refused(oa.ReasonInvalid, err.Error())), nil
					}
					ck, _ = st.UpdateCheckout(ck.ID, c.Identity.Email, "", a.AddressID)
					return oa.Answer(oa.Done("order@1", map[string]any{"checkout": ck, "pay": origin + "/pay/" + ck.ID})), nil
				}},
			{Def: oa.ToolDef{Name: "orders.get"}, Meta: oa.ToolMeta{Signin: "yes", Read: true},
				Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
					var a struct {
						ID string `json:"id"`
					}
					_ = json.Unmarshal(c.Args, &a)
					o, ok := st.GetOrder(a.ID)
					if !ok {
						return oa.Answer(oa.Refused(oa.ReasonUnavailable, "No such order.")), nil
					}
					return oa.Answer(oa.Done("order@1", o)), nil
				}},
		},
	}
	d.agent = &oa.Server{
		Doc:      oa.Document{Name: "Bench agent", Endpoint: agentOrigin + "/dcp"},
		Host:     hostOf(agentOrigin),
		Identity: d.agentID, KEMs: map[string]*oacrypto.KEMKey{"k1": agentKEM}, SignKID: "s1",
		Agents:   oa.StaticAgents{bizDoc: {Sign: d.bizID.Public(), PQ: "required", Hybrid: true}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{}, Path: "/dcp",
		Tools: []oa.Tool{{Def: oa.ToolDef{Name: "orders.update"}, Meta: oa.ToolMeta{Confirm: "none"},
			Handle: func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
				var o Order
				_ = json.Unmarshal(c.Args, &o)
				select {
				case d.received <- o.ID:
				default:
				}
				return oa.Answer(oa.Done("ack@1", map[string]any{"received": true})), nil
			}}},
	}
	return d
}

func (d *dcpWorld) businessMux() http.Handler {
	m := http.NewServeMux()
	m.Handle("/dcp", d.business)
	m.HandleFunc(oa.WellKnown, d.business.ServeDiscovery)
	return m
}

func (d *dcpWorld) agentMux() http.Handler {
	m := http.NewServeMux()
	m.Handle("/dcp", d.agent)
	m.HandleFunc(oa.WellKnown, d.agent.ServeDiscovery)
	return m
}
