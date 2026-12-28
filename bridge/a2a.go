package bridge

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

// UCP's A2A binding (ucp.dev/2026-08-25/specification/shopping/checkout/a2a): an Agent Card at
// /.well-known/agent-card.json advertising the UCP extension, and JSON-RPC message/send where a DataPart carries a
// structured action ({"action": "add_to_checkout", "product_id", "quantity"}, …) and the answer's DataPart carries
// {"a2a.ucp.checkout": <the UCP checkout>}. A context is one checkout; a messageId seen before gets the same answer.
// Natural-language parts are not read: the bridge runs no model, so a text-only message is told the actions it takes.

// UCPA2AExtension is the UCP extension's URI for A2A.
const UCPA2AExtension = "https://ucp.dev/" + UCPVersion + "/specification/reference"

type a2aState struct {
	mu       sync.Mutex
	contexts map[string]string  // contextId → checkout id; every contextId is one this bridge made (random, 128 bits)
	seen     map[string]seenMsg // contextId + messageId → the answer
	locks    map[string]*sync.Mutex
}

// a2aSeverity says whether trying the same thing again can work: a missing checkout or a malformed action never will
// (bug 16), the same words as the REST face (ucpFail)
func a2aSeverity(err error) string {
	var se *StoreError
	if errors.Is(err, ErrNotFound) || (errors.Is(err, ErrInvalid) && !errors.As(err, &se)) {
		return "unrecoverable"
	}
	return "recoverable"
}

// maxA2AQuantity is the most of one product one action may add.
const maxA2AQuantity = 1000

// lock serializes everything done in one context: the duplicate check, the action and the stored answer run as one.
func (st *a2aState) lock(contextID string) func() {
	st.mu.Lock()
	l := st.locks[contextID]
	if l == nil {
		l = &sync.Mutex{}
		st.locks[contextID] = l
	}
	st.mu.Unlock()
	l.Lock()
	return l.Unlock
}

type seenMsg struct {
	out map[string]any
	at  time.Time
}

func (b *Bridge) a2aCard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, 200, map[string]any{
		"name":               b.SiteName(r.Context()),
		"description":        "This store's checkout over UCP, through a DCP bridge: add products, set the buyer and the address, and hand the buyer to the store's own payment page.",
		"url":                b.Base + "/a2a",
		"version":            "1.0.0",
		"protocolVersion":    "0.3.0",
		"preferredTransport": "JSONRPC",
		"capabilities": map[string]any{"streaming": false, "pushNotifications": false, "extensions": []any{map[string]any{
			"uri": UCPA2AExtension, "description": "Business agent supporting UCP",
			"params": map[string]any{"capabilities": map[string]any{"dev.ucp.shopping.checkout": []any{map[string]any{"version": UCPVersion}}}},
		}}},
		"defaultInputModes":  []string{"application/json"},
		"defaultOutputModes": []string{"application/json"},
		"skills":             []any{map[string]any{"id": "ucp-checkout", "name": "Checkout", "description": "Actions: add_to_checkout, remove_from_checkout, update_checkout, get_checkout, complete_checkout, cancel_checkout.", "tags": []string{"commerce", "ucp", "checkout"}}},
	})
}

func (b *Bridge) a2a(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Message struct {
				MessageID string `json:"messageId"`
				ContextID string `json:"contextId"`
				Role      string `json:"role"`
				Parts     []struct {
					Kind string          `json:"kind"`
					Type string          `json:"type"`
					Text string          `json:"text"`
					Data json.RawMessage `json:"data"`
				} `json:"parts"`
			} `json:"message"`
		} `json:"params"`
	}
	rpc := func(v map[string]any) {
		v["jsonrpc"], v["id"] = "2.0", req.ID
		writeJSON(w, 200, v)
	}
	if err := readJSON(r, &req); err != nil {
		rpc(map[string]any{"error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}
	if req.Method != "message/send" {
		rpc(map[string]any{"error": map[string]any{"code": -32601, "message": "method not found"}})
		return
	}
	m := req.Params.Message
	// A2A: every message carries a messageId (the only guard against a retried add counting twice) and comes from
	// the user's side; an agent-role message is this bridge's own words echoed back (bugs 11, 15)
	if m.MessageID == "" || len(m.MessageID) > 256 || (m.Role != "" && m.Role != "user") {
		rpc(map[string]any{"error": map[string]any{"code": -32602, "message": "invalid params: a message needs a messageId and role user"}})
		return
	}
	st := b.a2aState()
	// a context is a capability: only an id this bridge handed out reaches a checkout, so a guessed or reused id
	// ("ctx-1") starts a fresh context of its own (bugs 6, 9)
	st.mu.Lock()
	_, known := st.contexts[m.ContextID]
	st.mu.Unlock()
	if !known {
		m.ContextID = newID()
	}
	unlock := st.lock(m.ContextID)
	defer unlock()
	// UCP: «business agents must leverage the messageId … to detect duplicate messages from platform retries»; a
	// messageId counts only inside its own context (bug 7), and the check and the action are one step (bugs 2, 3)
	seenKey := m.ContextID + "\x00" + m.MessageID
	if known {
		st.mu.Lock()
		got, dup := st.seen[seenKey]
		st.mu.Unlock()
		if dup && time.Since(got.at) < 24*time.Hour {
			rpc(map[string]any{"result": got.out})
			return
		}
	}
	var action map[string]json.RawMessage
	for _, p := range m.Parts {
		if (p.Kind == "data" || p.Type == "data") && len(p.Data) > 0 {
			var d map[string]json.RawMessage
			if json.Unmarshal(p.Data, &d) == nil && d["action"] != nil {
				action = d
			}
		}
	}
	reply := func(parts ...any) map[string]any {
		return map[string]any{"kind": "message", "role": "agent", "messageId": newID(), "contextId": m.ContextID, "parts": parts}
	}
	var out map[string]any
	failed := false
	if action == nil {
		out = reply(map[string]any{"kind": "text", "text": "Send a data part with an action: add_to_checkout {product_id, quantity}, remove_from_checkout {product_id}, update_checkout {buyer, fulfillment}, get_checkout, complete_checkout, cancel_checkout. Keep the contextId this answer carries."})
	} else {
		c, err := b.a2aAction(r, st, m.ContextID, action)
		if err != nil {
			failed = true
			out = reply(map[string]any{"kind": "data", "data": map[string]any{"a2a.ucp.checkout": map[string]any{"ucp": ucpEnv("error"), "messages": []any{map[string]any{"type": "error", "code": errCode(err), "severity": a2aSeverity(err), "content": err.Error()}}}}})
		} else {
			out = reply(map[string]any{"kind": "data", "data": map[string]any{"a2a.ucp.checkout": b.ucpCheckout(c)}})
		}
	}
	st.mu.Lock()
	if _, ok := st.contexts[m.ContextID]; !ok {
		st.contexts[m.ContextID] = "" // handed out: the next message may name it
	}
	// an error is not kept: a retry after its cause is fixed runs again (bug 8)
	if !failed {
		if len(st.seen) > 50_000 {
			for k, v := range st.seen {
				if time.Since(v.at) > 24*time.Hour {
					delete(st.seen, k)
				}
			}
		}
		st.seen[seenKey] = seenMsg{out: out, at: time.Now()}
	}
	st.mu.Unlock()
	rpc(map[string]any{"result": out})
}

func (b *Bridge) a2aState() *a2aState {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.a2a2 == nil {
		b.a2a2 = &a2aState{contexts: map[string]string{}, seen: map[string]seenMsg{}, locks: map[string]*sync.Mutex{}}
	}
	return b.a2a2
}

func (b *Bridge) a2aAction(r *http.Request, st *a2aState, contextID string, d map[string]json.RawMessage) (*Checkout, error) {
	ctx := r.Context()
	var name string
	_ = json.Unmarshal(d["action"], &name)
	st.mu.Lock()
	id := st.contexts[contextID]
	st.mu.Unlock()
	keep := func(c *Checkout, err error) (*Checkout, error) {
		if err == nil {
			st.mu.Lock()
			st.contexts[contextID] = c.ID
			st.mu.Unlock()
		}
		return c, err
	}
	current := func() ([]Want, error) {
		if id == "" {
			return nil, nil
		}
		c, err := b.Get(ctx, id)
		if errors.Is(err, ErrNotFound) || (err == nil && (c.Status == "canceled" || c.Status == "completed")) {
			id = "" // the last checkout ended or expired: this context starts a new one (bug 5)
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var ws []Want
		for _, l := range c.Lines {
			ws = append(ws, Want{ProductID: l.ProductID, Quantity: l.Quantity})
		}
		return ws, nil
	}
	switch name {
	case "add_to_checkout", "remove_from_checkout":
		var pid string
		q := 1
		if json.Unmarshal(d["product_id"], &pid) != nil {
			return nil, errors.Join(ErrInvalid, errors.New("product_id is a string"))
		}
		if raw, ok := d["quantity"]; ok {
			// a whole number from 1 to 1000; anything else is refused, never read as 1 or as a subtraction (bugs 1, 10)
			if json.Unmarshal(raw, &q) != nil || q < 1 || q > maxA2AQuantity {
				return nil, errors.Join(ErrInvalid, errors.New("quantity is a whole number from 1 to 1000"))
			}
		}
		if pid == "" {
			return nil, errors.Join(ErrInvalid, errors.New("product_id"))
		}
		ws, err := current()
		if err != nil {
			return nil, err
		}
		var next []Want
		added := false
		for _, w := range ws {
			if w.ProductID == pid {
				if name == "remove_from_checkout" {
					continue
				}
				if w.Quantity += q; w.Quantity > maxA2AQuantity {
					return nil, errors.Join(ErrInvalid, errors.New("quantity is a whole number from 1 to 1000"))
				}
				added = true
			}
			next = append(next, w)
		}
		if name == "add_to_checkout" && !added {
			next = append(next, Want{ProductID: pid, Quantity: q})
		}
		if id == "" {
			return keep(b.Create(ctx, Input{Items: next}))
		}
		if len(next) == 0 {
			return keep(b.Cancel(ctx, id))
		}
		return keep(b.Update(ctx, id, Input{Items: next}))
	case "update_checkout":
		if id == "" {
			return nil, errors.Join(ErrNotFound, errors.New("no checkout in this context yet: add_to_checkout first"))
		}
		var in ucpIn
		raw, _ := json.Marshal(d)
		if err := json.Unmarshal(raw, &in); err != nil {
			// a buyer or fulfillment of the wrong shape is refused, not read as «nothing to change» (bug 10)
			return nil, errors.Join(ErrInvalid, errors.New("update_checkout: "+err.Error()))
		}
		u := in.input()
		u.Items = nil // lines change only through add and remove here
		return keep(b.Update(ctx, id, u))
	case "get_checkout":
		return b.Get(ctx, id)
	case "complete_checkout":
		return b.Complete(ctx, id)
	case "cancel_checkout":
		return b.Cancel(ctx, id)
	}
	return nil, errors.Join(ErrInvalid, errors.New("unknown action "+name))
}

// index is every door of this store in one answer: what a platform reads to pick its protocol.
func (b *Bridge) index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=3600")
	doors := map[string]any{
		"dcp":      b.Store,
		"ucp":      map[string]any{"profile": b.Base + "/.well-known/ucp", "rest": b.Base + "/ucp/v1", "mcp": b.Base + "/ucp/mcp", "a2a": b.Base + "/.well-known/agent-card.json"},
		"mcp":      b.Base + "/mcp",
		"a2a_card": b.Base + "/.well-known/agent-card.json",
	}
	if b.ACPToken != "" {
		doors["acp"] = map[string]any{"base": b.Base, "version": ACPVersion, "auth": "Authorization: Bearer (given by the store's operator)"}
	}
	writeJSON(w, 200, map[string]any{"name": b.SiteName(r.Context()), "protocols": doors,
		"payment": "The buyer pays on the store's own page: checkouts end in requires_escalation with a continue_url."})
}
