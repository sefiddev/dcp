package oa

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// bugs 2275, 3410, 3417: an overlong key is refused, and a bad step stops the pipeline before any step runs
func TestKeyTooLongAndPipelineCheckedFirst(t *testing.T) {
	w, runs := fastWorld(t)
	ctx := context.Background()
	if _, err := w.client.Call(ctx, w.site, "order.place", map[string]string{"item": "p"}, CallOptions{IdempotencyKey: strings.Repeat("k", 129)}); err == nil {
		t.Fatal("a 129-byte key was taken")
	}
	_, err := w.client.Pipeline(ctx, w.site, []Step{
		{ID: "a", Name: "order.place", Arguments: raw(map[string]string{"item": "p"})},
		{ID: "a", Name: "order.get", Arguments: raw(map[string]string{"id": "x"})},
	}, CallOptions{IdempotencyKey: NewKey()})
	if err == nil || runs.Load() != 0 {
		t.Fatalf("duplicate step ids: %v, %d runs", err, runs.Load())
	}
}

// bug 2082: an error to a request whose id is unknown says "id": null
func TestRPCErrNullID(t *testing.T) {
	b, _ := json.Marshal(rpcErr(nil, CodeInvalidParams, "x"))
	if !strings.Contains(string(b), `"id":null`) {
		t.Fatalf("%s", b)
	}
}

// bug 2990: an empty cursor never replaces a useful one
func TestNotifierKeepsCursor(t *testing.T) {
	n := &Notifier{}
	n.Moved("https://a.example/n", "c1", 1)
	n.Moved("https://a.example/n", "", 1)
	if p := n.pending["https://a.example/n"]; p.Cursor != "c1" || p.Count != 2 {
		t.Fatalf("%+v", p)
	}
}

// bug 2071: a pipeline passes big numbers through exactly
func TestDecodeNumbersExact(t *testing.T) {
	v, err := decodeNumbers([]byte(`{"id":9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if string(b) != `{"id":9007199254740993}` {
		t.Fatalf("%s", b)
	}
}

var _ = atomic.Int64{}
var _ = time.Second
