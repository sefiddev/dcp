package oa

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oacrypto"
)

// A keyed call that first asks for missing input must run again when the agent retries with the answer (bug
// keyed-elicitation-replayed): the form is never kept as the key's answer.
func TestKeyedInputRequiredIsNotReplayed(t *testing.T) {
	w := newWorld(t, false, false, "preferred")
	ctx := context.Background()
	me := &Claims{Phone: "+989120000000", Via: "business"}
	key := NewKey()
	r, err := w.client.Call(ctx, w.site, "addresses.add", map[string]string{"city": "Tehran"}, CallOptions{Identity: me, IdempotencyKey: key})
	if err != nil || r.ResultType != "input_required" {
		t.Fatalf("first: %+v %v", r, err)
	}
	r, err = w.client.Call(ctx, w.site, "addresses.add", map[string]string{"city": "Tehran"}, CallOptions{Identity: me, IdempotencyKey: key, Inputs: map[string]json.RawMessage{"postcode": json.RawMessage(`{"postcode":"12345"}`)}})
	if err != nil || r.StructuredContent == nil || r.StructuredContent.Status != StatusDone {
		t.Fatalf("answered retry got the kept form back: %+v %v", r, err)
	}
}

// A server with no signing key says it cannot serve, every time, never a 200 with an empty body
// (bug go-nil-identity-empty-discovery).
func TestDiscoveryWithoutIdentityFails(t *testing.T) {
	s := &Server{}
	for i := 0; i < 2; i++ {
		if b, err := s.Discovery(); err == nil || len(b) != 0 {
			t.Fatalf("try %d: %q %v", i, b, err)
		}
		rec := httptest.NewRecorder()
		s.ServeDiscovery(rec, httptest.NewRequest(http.MethodGet, WellKnown, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("try %d: status %d", i, rec.Code)
		}
	}
}

// A signed document whose endpoint is plain http to a public host, a cloud metadata address, or this machine while
// the document is not local, is refused before any call (bug discovery-endpoint-not-checked-ssrf-and-downgrade).
func TestDiscoverRefusesUnsafeEndpoint(t *testing.T) {
	id, _ := oacrypto.NewIdentity(false)
	for _, ep := range []string{"http://shop.example/oa", "https://169.254.169.254/latest", "ftp://shop.example/oa"} {
		d := Document{Name: "shop", Endpoint: ep, PQ: "preferred"}
		d.MCP = []string{MCPVersion}
		d.Keys.Sign = []Key{{KID: "k1", Alg: id.Public().Alg, Pub: id.Public().Encode()}}
		d.Signatures, d.SigningKeys = SigProfile, []oacrypto.JWK{id.Public().JWK()}
		body, err := SignDocument(d, id, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.Write(body) }))
		c := &Client{Pins: &MemoryPins{}}
		_, err = c.Discover(context.Background(), ts.URL+WellKnown)
		ts.Close()
		if err == nil || !strings.Contains(err.Error(), "endpoint") {
			t.Fatalf("%s: %v", ep, err)
		}
	}
}
