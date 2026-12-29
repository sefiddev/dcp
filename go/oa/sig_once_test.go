package oa

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oacrypto"
)

// The replay rule of the standard road (spec §4.0), found by the review of the WordPress plugin on 2026-12-29: the
// record was made from the header's text, kept for less time than a signature can pass, and not made for reads.

// send sends body again under req's own signature headers, changed by with.
func resend(t *testing.T, w *world, req *http.Request, body []byte, with map[string]string) int {
	t.Helper()
	again, _ := http.NewRequest(http.MethodPost, w.site.Endpoint.String(), bytes.NewReader(body))
	for _, h := range []string{"Signature", "Signature-Input", "Content-Digest", HeaderSignatureAgent} {
		again.Header.Set(h, req.Header.Get(h))
	}
	for k, v := range with {
		again.Header.Set(k, v)
	}
	code, _ := status(t, again)
	return code
}

func TestSignatureIsOneHoweverItIsWritten(t *testing.T) {
	w := signedWorld(t)
	body := callBody("cart.add", `{"quantity":1}`)
	req := signedRequest(t, w, w.client.Identity, w.client.AgentURL, body)
	sig := req.Header.Get("Signature") // sig1=:…==:
	if code, _ := status(t, req); code != http.StatusOK {
		t.Fatalf("first: %d", code)
	}
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	end := strings.LastIndex(sig, "==:")
	loose := sig[:end-1] + string(abc[strings.IndexByte(abc, sig[end-1])^1]) + sig[end:]
	for what, v := range map[string]string{"itself": sig, "unused base64 bits": loose, "another signature beside it": sig + ", x=:AAAA:", "another before it": "x=:AAAA:, " + sig, "a parameter": sig + ";a=1", "a space": sig + " "} {
		if code := resend(t, w, req, body, map[string]string{"Signature": v}); code != http.StatusUnauthorized {
			t.Errorf("sent again with %s: %d", what, code)
		}
	}
}

func TestSignedPrivateReadIsAnsweredOnce(t *testing.T) {
	w := signedWorld(t)
	w.srv.Tools = append(w.srv.Tools, Tool{Def: ToolDef{Name: "orders.mine"}, Meta: ToolMeta{Read: true}, Handle: func(context.Context, *Call) (*CallResult, error) {
		return Answer(Done("order-list@1", map[string]any{"orders": []string{"private"}})), nil
	}})
	w.srv.byName["orders.mine"] = &w.srv.Tools[len(w.srv.Tools)-1]
	mine := callBody("orders.mine", `{}`)
	chain := []byte(`{"jsonrpc":"2.0","id":1,"method":"dcp/pipeline","params":{"steps":[{"id":"a","name":"products.search","arguments":{}},{"id":"b","name":"orders.mine","arguments":{}}]}}`)
	for what, body := range map[string][]byte{"a private read": mine, "a chain with one": chain} {
		req := signedRequest(t, w, w.client.Identity, w.client.AgentURL, body)
		if code, out := status(t, req); code != http.StatusOK || !strings.Contains(out, "private") {
			t.Fatalf("%s: %d %s", what, code, out)
		}
		if code := resend(t, w, req, body, nil); code != http.StatusUnauthorized {
			t.Errorf("%s sent again: %d", what, code)
		}
	}
}

// guardTimes is a replay guard that notes how long it was asked to remember.
type guardTimes struct{ min time.Duration }

func (g *guardTimes) Seen(_, _ string, ttl time.Duration) bool {
	if g.min == 0 || ttl < g.min {
		g.min = ttl
	}
	return false
}

func TestSignatureIsKeptLongerThanItCanPass(t *testing.T) {
	w := signedWorld(t)
	g := &guardTimes{}
	w.srv.Replay = g
	body := callBody("cart.add", `{"quantity":1}`)
	if code, _ := status(t, signedRequest(t, w, w.client.Identity, w.client.AgentURL, body)); code != http.StatusOK {
		t.Fatalf("first: %d", code)
	}
	// the library takes a clock up to a minute ahead, then the window, then five seconds of skew
	if g.min < 2*SigWindow+5*time.Second {
		t.Fatalf("a used signature is remembered %s", g.min)
	}
}

func TestTwoRequestsNeverShareASignature(t *testing.T) {
	id, _ := oacrypto.NewIdentity(false)
	seen := map[string]bool{}
	for range 50 { // fifty processes of one agent asking the same thing in one second
		c := &Client{Identity: id, AgentURL: "https://agent.example/x.json"}
		b, err := c.request("tools/call", map[string]string{"name": "orders.mine"})
		if err != nil || seen[string(b)] {
			t.Fatalf("the same request twice: %s %v", b, err)
		}
		seen[string(b)] = true
	}
}
