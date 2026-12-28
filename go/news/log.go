package news

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// Log keeps the latest news in this process and answers MCP Events from it (oa.Server.Events). A business with a
// database keeps the same: the envelopes with a rising number.
type Log struct {
	// Max is how many pieces are kept; default 1000
	Max int
	// May says whether an agent may read a piece of private news; nil lets nobody. A plain caller never may.
	May func(agent string, e Envelope) bool

	mu    sync.Mutex
	epoch string
	first int64 // the number of items[0]
	items []Envelope
}

// Add keeps a signed envelope; the same id twice is kept once.
func (l *Log) Add(e Envelope) error {
	if err := e.ready(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if slices.ContainsFunc(l.items, func(x Envelope) bool { return x.ID == e.ID }) {
		return nil
	}
	l.start()
	l.items = append(l.items, e)
	max := l.Max
	if max <= 0 {
		max = 1000
	}
	if n := len(l.items) - max; n > 0 {
		l.items = slices.Clone(l.items[n:])
		l.first += int64(n)
	}
	return nil
}

func (l *Log) start() {
	if l.epoch == "" {
		var b [6]byte
		_, _ = rand.Read(b[:])
		l.epoch, l.first = hex.EncodeToString(b[:]), 1
	}
}

// All is every piece kept, oldest first; FeedFile leaves the private ones out.
func (l *Log) All() []Envelope {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.items)
}

var types = []struct{ name, title, says string }{
	{ProductBack, "Back in stock", "A product that was out of stock can be bought again."},
	{ProductPrice, "Price changed", "A product's price changed."},
	{ProductChanged, "Product changed", "Something else about a product changed."},
	{OrderChanged, "Order changed", "An order moved on: confirmed, shipped, delivered, refunded."},
	{PaymentResult, "Payment result", "A payment went through or did not."},
	{RequestAnswer, "Request answered", "The business answered a request."},
	{MessageToBuyer, "Message", "A message from the business to one person."},
}

// EventTypes is the events/list answer: the well-known types, by poll.
func (l *Log) EventTypes(context.Context) ([]oa.EventType, error) {
	in := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"Only news about the thing with this id."}},"additionalProperties":false}`)
	out := []oa.EventType{}
	for _, t := range types {
		out = append(out, oa.EventType{Name: t.name, Title: t.title, Description: t.says, Delivery: []string{"poll"}, InputSchema: in, PayloadSchema: payloadSchema})
	}
	return out, nil
}

var payloadSchema = json.RawMessage(`{"type":"object","required":["news","id","type","about","time","from","audience","text","jws"],"properties":{"news":{"const":"1"},"id":{"type":"string"},"type":{"type":"string"},"about":{"type":"object","required":["kind","id"],"properties":{"kind":{"type":"string"},"id":{"type":"string"}}},"time":{"type":"string","format":"date-time"},"from":{"type":"string","format":"uri"},"audience":{"enum":["public","private"]},"text":{"type":"string"},"lang":{"type":"string"},"url":{"type":"string","format":"uri"},"data":{"type":"object"},"jws":{"type":"string"}}}`)

// PollEvents is the events/poll answer.
func (l *Log) PollEvents(_ context.Context, agent string, p oa.EventPoll) (oa.EventPage, error) {
	if !slices.ContainsFunc(types, func(t struct{ name, title, says string }) bool { return t.name == p.Name }) {
		return oa.EventPage{}, &oa.RPCError{Code: oa.CodeNotFound, Message: "no such event", Data: map[string]string{"kind": "event"}}
	}
	var a struct {
		ID string `json:"id"`
	}
	if len(p.Arguments) > 0 && json.Unmarshal(p.Arguments, &a) != nil {
		return oa.EventPage{}, &oa.RPCError{Code: oa.CodeInvalidParams, Message: "bad arguments"}
	}
	max := p.MaxEvents
	if max <= 0 || max > 100 {
		max = 100
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.start()
	end := l.first + int64(len(l.items)) // the number the next piece will have
	page := oa.EventPage{Events: []oa.EventOccurrence{}, NextPollMs: 30_000}
	at := func(n int64) string { return l.epoch + "." + strconv.FormatInt(n, 10) }
	next := end
	if p.Cursor != "" { // none is «from now on»
		ep, num, _ := strings.Cut(p.Cursor, ".")
		n, err := strconv.ParseInt(num, 10, 64)
		switch {
		case err != nil || ep != l.epoch || n > end || n < 1:
			page.Truncated = true // another life of this log: nothing to continue from
		case n < l.first:
			next, page.Truncated = l.first, true
		default:
			next = n
		}
	}
	for ; next < end; next++ {
		e := l.items[next-l.first]
		if e.Type != p.Name || (a.ID != "" && e.About.ID != a.ID) || !l.mayRead(agent, e) {
			continue
		}
		if p.MaxAgeMs > 0 && time.Since(e.at()) > time.Duration(min(p.MaxAgeMs, 1<<40))*time.Millisecond {
			page.Truncated = true
			continue
		}
		if len(page.Events) == max {
			page.HasMore = true
			break
		}
		o, err := MCPOccurrence(e, "")
		if err != nil {
			return page, err
		}
		page.Events = append(page.Events, o)
	}
	page.Cursor = at(next)
	return page, nil
}

func (l *Log) mayRead(agent string, e Envelope) bool {
	return e.Audience == Public || (agent != "" && l.May != nil && l.May(agent, e))
}

func itoa(n int) string { return strconv.Itoa(n) }
