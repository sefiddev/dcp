package oa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fastWorld adds a write tool that counts its runs and a confirmed tool, on a DCP 1.0 business.
func fastWorld(t *testing.T) (*world, *atomic.Int64) {
	t.Helper()
	w := newWorld(t, true, true, "preferred")
	runs := &atomic.Int64{}
	w.srv.Tools = append(w.srv.Tools,
		Tool{Def: ToolDef{Name: "order.place"}, Meta: ToolMeta{Confirm: "yes"},
			Handle: func(_ context.Context, c *Call) (*CallResult, error) {
				n := runs.Add(1)
				var a struct {
					Item string `json:"item"`
				}
				_ = json.Unmarshal(c.Args, &a)
				return Answer(Done("order@1", map[string]any{"id": "ord" + a.Item, "run": n, "lines": []map[string]string{{"sku": a.Item}}})), nil
			}},
		Tool{Def: ToolDef{Name: "order.get"}, Meta: ToolMeta{Read: true},
			Handle: func(_ context.Context, c *Call) (*CallResult, error) {
				var a struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal(c.Args, &a)
				if a.ID == "" {
					return Answer(Refused(ReasonInvalid, "Which order?")), nil
				}
				return Answer(Done("order@1", map[string]string{"id": a.ID, "status": "confirmed"})), nil
			}})
	w.srv.once = sync.Once{}
	return w, runs
}

func noSession(w *world) {
	w.client.mu.Lock()
	w.client.sessions = nil
	w.client.mu.Unlock()
}

// §13.1: the first call rides the hello when it is a read or carries a key; anything else waits for the session.
func TestHelloCarriesTheFirstCall(t *testing.T) {
	w, runs := fastWorld(t)
	ctx := context.Background()
	if w.site.Doc.DCP != "1" {
		t.Fatal("the document does not say DCP 1.0")
	}
	var posts atomic.Int64
	w.client.HTTP = countingClient(&posts)

	// a read, no session yet: one POST opens the session and answers
	r, err := w.client.Call(ctx, w.site, "order.get", map[string]string{"id": "o1"}, CallOptions{Read: true})
	if err != nil || r.StructuredContent.Status != StatusDone {
		t.Fatalf("early read: %v", err)
	}
	if posts.Load() != 1 {
		t.Fatalf("a read with no session took %d requests, want 1", posts.Load())
	}
	// and the session it opened is used after that
	if _, err := w.client.Call(ctx, w.site, "order.get", map[string]string{"id": "o1"}, CallOptions{Read: true}); err != nil || posts.Load() != 2 {
		t.Fatalf("the next call: %v, %d requests", err, posts.Load())
	}

	// a write with a key rides too
	noSession(w)
	posts.Store(0)
	if _, err := w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "a"}, CallOptions{IdempotencyKey: NewKey()}); err != nil || posts.Load() != 1 || runs.Load() != 1 {
		t.Fatalf("keyed write: %v, %d requests, %d runs", err, posts.Load(), runs.Load())
	}

	// a write the caller wrongly calls a read: the business does not run it in the first flight, and it still
	// runs, once, in the session
	noSession(w)
	posts.Store(0)
	if _, err := w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "b"}, CallOptions{Read: true}); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 2 || runs.Load() != 2 {
		t.Fatalf("an unkeyed write: %d requests (want 2), %d runs (want 2)", posts.Load(), runs.Load())
	}
}

// a hello is taken once
func TestHelloReplayRefused(t *testing.T) {
	w, _ := fastWorld(t)
	ctx := context.Background()
	var kept []byte
	w.client.HTTP = recordingClient(&kept)
	if _, err := w.client.Call(ctx, w.site, "order.get", map[string]string{"id": "o1"}, CallOptions{Read: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kept), "dcp/hello") {
		t.Fatal("no hello was recorded")
	}
	resp, body := postRaw(t, w.site.Endpoint.String(), kept)
	if resp != 200 || !strings.Contains(body, "already used") {
		t.Fatalf("a replayed hello: %d %s", resp, body)
	}
}

// §13.2: the same key is the same call
func TestIdempotency(t *testing.T) {
	w, runs := fastWorld(t)
	ctx := context.Background()
	key := NewKey()
	first, err := w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "x"}, CallOptions{IdempotencyKey: key})
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "x"}, CallOptions{IdempotencyKey: key})
	if err != nil || runs.Load() != 1 || string(again.StructuredContent.Data) != string(first.StructuredContent.Data) {
		t.Fatalf("a retry ran again: %v, %d runs", err, runs.Load())
	}
	// the key with another request is refused, and nothing runs
	_, err = w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "y"}, CallOptions{IdempotencyKey: key})
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != CodeIdempotencyConflict || runs.Load() != 1 {
		t.Fatalf("a reused key: %v, %d runs", err, runs.Load())
	}
	// without a key, a second call is a second order
	_, _ = w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "x"}, CallOptions{})
	_, _ = w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "x"}, CallOptions{})
	if runs.Load() != 3 {
		t.Fatalf("unkeyed calls: %d runs, want 3", runs.Load())
	}
	// twenty at once under one key: one run
	runs.Store(0)
	key = NewKey()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "z"}, CallOptions{IdempotencyKey: key})
		}()
	}
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("twenty at once: %d runs", runs.Load())
	}
}

// §13.3: several calls, one round trip, a later step reading an earlier one
func TestPipeline(t *testing.T) {
	w, runs := fastWorld(t)
	ctx := context.Background()
	if _, err := w.client.Call(ctx, w.site, "order.get", map[string]string{"id": "warm"}, CallOptions{Read: true}); err != nil {
		t.Fatal(err)
	}
	var posts atomic.Int64
	w.client.HTTP = countingClient(&posts)
	steps := []Step{
		{ID: "place", Name: "order.place", Arguments: raw(map[string]string{"item": "p"})},
		{ID: "read", Name: "order.get", Arguments: raw(map[string]any{"id": From("place", "/id")})},
		{ID: "line", Name: "order.get", Arguments: raw(map[string]any{"id": From("place", "/lines/0/sku")})},
	}
	key := NewKey()
	got, err := w.client.Pipeline(ctx, w.site, steps, CallOptions{IdempotencyKey: key})
	if err != nil || len(got) != 3 || posts.Load() != 1 {
		t.Fatalf("pipeline: %v, %d steps, %d requests", err, len(got), posts.Load())
	}
	if !strings.Contains(string(got[1].Result.StructuredContent.Data), `"ordp"`) || !strings.Contains(string(got[2].Result.StructuredContent.Data), `"p"`) {
		t.Fatalf("references: %s %s", got[1].Result.StructuredContent.Data, got[2].Result.StructuredContent.Data)
	}
	// the whole pipeline again under its key: nothing runs twice
	if _, err := w.client.Pipeline(ctx, w.site, steps, CallOptions{IdempotencyKey: key}); err != nil || runs.Load() != 1 {
		t.Fatalf("a retried pipeline: %v, %d runs", err, runs.Load())
	}
	// it stops at the first step that is not done, and says how far it went
	got, err = w.client.Pipeline(ctx, w.site, []Step{
		{ID: "a", Name: "order.get", Arguments: raw(map[string]string{})},
		{ID: "b", Name: "order.place", Arguments: raw(map[string]string{"item": "never"})},
	}, CallOptions{})
	if err != nil || len(got) != 1 || got[0].Result.StructuredContent.Status != StatusRefused || runs.Load() != 1 {
		t.Fatalf("a refused step: %v, %d steps, %d runs", err, len(got), runs.Load())
	}
	// a reference to nothing stops there too
	got, _ = w.client.Pipeline(ctx, w.site, []Step{
		{ID: "a", Name: "order.get", Arguments: raw(map[string]string{"id": "o"})},
		{ID: "b", Name: "order.get", Arguments: raw(map[string]any{"id": From("a", "/nothing/here")})},
	}, CallOptions{})
	if len(got) != 2 || got[1].Error == nil {
		t.Fatalf("a bad reference: %+v", got)
	}
}

// §13.4: a confirmed action comes back with the business's signature over the request and the answer
func TestReceipt(t *testing.T) {
	w, _ := fastWorld(t)
	ctx := context.Background()
	args := map[string]string{"item": "r"}
	res, err := w.client.Call(ctx, w.site, "order.place", args, CallOptions{})
	if err != nil {
		t.Fatal(err)
	}
	business, _ := w.site.Doc.SignKey()
	if _, err := VerifyReceipt(business, w.srv.Host, w.client.AgentURL, "order.place", args, res); err != nil {
		t.Fatalf("the receipt: %v", err)
	}
	// it is of this request and this answer, no other
	if _, err := VerifyReceipt(business, w.srv.Host, w.client.AgentURL, "order.place", map[string]string{"item": "other"}, res); err == nil {
		t.Fatal("the receipt held for other arguments")
	}
	changed := *res
	e := *res.StructuredContent
	e.Data = json.RawMessage(`{"id":"ordr","run":1,"total":1}`)
	changed.StructuredContent = &e
	if _, err := VerifyReceipt(business, w.srv.Host, w.client.AgentURL, "order.place", args, &changed); err == nil {
		t.Fatal("the receipt held for a changed result")
	}
	if _, err := VerifyReceipt(business, w.srv.Host, "https://other.example/doc", "order.place", args, res); err == nil {
		t.Fatal("the receipt held for another agent")
	}
	// a read has none
	r, _ := w.client.Call(ctx, w.site, "order.get", map[string]string{"id": "o"}, CallOptions{})
	if _, has := r.Meta[MetaReceipt]; has {
		t.Fatal("a read got a receipt")
	}
}

// §13.5: the business reaches an agent that has no endpoint, down the agent's own session
func TestListen(t *testing.T) {
	w, _ := fastWorld(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	heard := make(chan string, 4)
	go func() {
		_ = w.client.Listen(ctx, w.site, func(_ context.Context, name string, args json.RawMessage) *CallResult {
			heard <- name + " " + string(args)
			return Answer(Done("ack@1", map[string]bool{"received": true}))
		})
	}()
	tellCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := w.srv.Tell(tellCtx, w.client.AgentURL, "payment.result", map[string]string{"order": "o1", "status": "paid"})
	if err != nil || res.StructuredContent == nil || res.StructuredContent.Status != StatusDone {
		t.Fatalf("tell: %v %+v", err, res)
	}
	select {
	case got := <-heard:
		if !strings.Contains(got, "payment.result") || !strings.Contains(got, `"paid"`) {
			t.Fatalf("heard %q", got)
		}
	default:
		t.Fatal("the agent heard nothing")
	}
	// a second one, on the same listen loop
	if _, err := w.srv.Tell(tellCtx, w.client.AgentURL, "order.shipped", map[string]string{"order": "o1"}); err != nil {
		t.Fatal(err)
	}
	// no one listens for another agent: the tell ends with its context, never hangs
	short, c2 := context.WithTimeout(ctx, 200*time.Millisecond)
	defer c2()
	if _, err := w.srv.Tell(short, "https://nobody.example/doc", "x", nil); err == nil {
		t.Fatal("a tell to no one returned")
	}
}

// a DCP 1.0 agent with a business built on the draft: the base handshake, nothing of §13, everything else as before
func TestAgentWithDraftBusiness(t *testing.T) {
	w := newWorldRev(t, true, true, "preferred", "draft+ref")
	ctx := context.Background()
	if w.site.Doc.DCP != "" {
		t.Fatal("a draft business must not say DCP")
	}
	if _, err := w.client.Call(ctx, w.site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Guest: "g", Read: true, IdempotencyKey: NewKey()}); err != nil {
		t.Fatalf("call: %v", err)
	}
	if _, err := w.client.Pipeline(ctx, w.site, []Step{{ID: "a", Name: "cart.add"}}, CallOptions{}); err == nil {
		t.Fatal("a pipeline was sent to a business that does not speak it")
	}
}
