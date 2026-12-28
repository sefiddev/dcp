package oa

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A retry of a signed-in call, seconds later, carries a freshly signed identity (another iat, or a reference in place
// of the claims): it is the same person, so it gets the first answer, on both roads. Found while writing «dcp
// check», 2026-12-27: the key was compared over the identity's bytes, so every honest retry was refused with -32014.
func TestRetryWithAFreshIdentityIsTheSameCall(t *testing.T) {
	for _, road := range []string{"", "sealed"} {
		w := newWorld(t, true, false, "preferred")
		w.client.Road = road
		ctx := context.Background()
		key := NewKey()
		call := func(phone string, later time.Duration) (*CallResult, error) {
			w.client.Now = func() time.Time { return time.Now().Add(later) }
			return w.client.Call(ctx, w.site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Identity: &Claims{Phone: phone, Via: "business"}, IdempotencyKey: key})
		}
		if _, err := call("+358401", 0); err != nil {
			t.Fatal(err)
		}
		r, err := call("+358401", 3*time.Second)
		if err != nil || string(r.Meta[MetaReplayed]) != "true" {
			t.Fatalf("road %q: a retry with a fresh identity: %+v %v", road, r, err)
		}
		var rpc *RPCError
		if _, err := call("+358402", 0); !errors.As(err, &rpc) || rpc.Code != CodeIdempotencyConflict {
			t.Fatalf("road %q: another person under the same key: %v", road, err) // bug 2278 stays closed
		}
	}
}
