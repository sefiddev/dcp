package oacrypto

import (
	"encoding/json"
	"testing"
	"time"
)

func helloPair(t *testing.T, hybrid bool) (*Identity, *KEMKey) {
	t.Helper()
	agent, err := NewIdentity(hybrid)
	if err != nil {
		t.Fatal(err)
	}
	kem, err := NewKEMKey(hybrid)
	if err != nil {
		t.Fatal(err)
	}
	return agent, kem
}

// onTheWire is the hello as the business reads it: parsed from JSON, with the signed bytes kept.
func onTheWire(t *testing.T, r HelloRequest) HelloRequest {
	t.Helper()
	b, _ := json.Marshal(r)
	out, err := ParseHelloRequest(b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHello(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		agent, kem := helloPair(t, hybrid)
		now := time.Now()
		p, err := StartHello(agent, "https://agent.example/doc", "k1", kem.Public(), hybrid, now)
		if err != nil {
			t.Fatal(err)
		}
		// the first flight: one request under the early key, opened by the business before it has answered
		first, err := p.Early().Seal("POST", "/dcp", []byte(`{"early":1}`), now)
		if err != nil {
			t.Fatal(err)
		}
		biz, early, ans, err := AcceptHello(kem, onTheWire(t, p.Request()), agent.Public(), hybrid, now)
		if err != nil {
			t.Fatal(err)
		}
		got, err := early.Open("POST", "/dcp", first, &MemoryGuard{}, now)
		if err != nil || string(got) != `{"early":1}` {
			t.Fatalf("early: %v %q", err, got)
		}
		sess, err := p.Finish(ans, now)
		if err != nil {
			t.Fatal(err)
		}
		// both directions under the final keys
		m, _ := sess.Seal("POST", "/dcp", []byte("a->b"), now)
		if got, err := biz.Open("POST", "/dcp", m, &MemoryGuard{}, now); err != nil || string(got) != "a->b" {
			t.Fatalf("a->b: %v", err)
		}
		m, _ = biz.Seal("POST", "/dcp", []byte("b->a"), now)
		if got, err := sess.Open("POST", "/dcp", m, &MemoryGuard{}, now); err != nil || string(got) != "b->a" {
			t.Fatalf("b->a: %v", err)
		}
		// the first flight's keys open nothing of the session, and the session's keys nothing of the first flight
		if _, err := early.Open("POST", "/dcp", Sealed{Session: early.ID, Nonce: m.Nonce, Time: m.Time, Body: m.Body}, nil, now); err == nil {
			t.Fatal("the early key opened a session message")
		}
	}
}

func TestHelloRefuses(t *testing.T) {
	agent, kem := helloPair(t, true)
	now := time.Now()
	start := func() *PendingHello {
		p, err := StartHello(agent, "https://agent.example/doc", "k1", kem.Public(), true, now)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// a changed hello: the signature no longer holds
	r := start().Request()
	r.KID = "k2"
	if _, _, _, err := AcceptHello(kem, onTheWire(t, r), agent.Public(), true, now); err == nil {
		t.Fatal("a tampered hello was accepted")
	}
	// another agent's key
	other, _ := NewIdentity(true)
	if _, _, _, err := AcceptHello(kem, onTheWire(t, start().Request()), other.Public(), true, now); err == nil {
		t.Fatal("a hello signed by someone else was accepted")
	}
	// an old hello
	if _, _, _, err := AcceptHello(kem, onTheWire(t, start().Request()), agent.Public(), true, now.Add(MaxSkew+time.Second)); err != ErrStale {
		t.Fatalf("a stale hello: %v", err)
	}
	// a classic hello between two post-quantum parties
	classicAgent, _ := NewIdentity(false)
	pc, _ := StartHello(classicAgent, "https://agent.example/doc", "k1", kem.Public(), false, now)
	if _, _, _, err := AcceptHello(kem, onTheWire(t, pc.Request()), classicAgent.Public(), true, now); err != ErrDowngrade {
		t.Fatalf("a downgrade: %v", err)
	}

	// key confirmation: an answer from someone who does not hold the business's session key
	p := start()
	wrong, _ := NewKEMKey(true)
	if _, _, ans, err := AcceptHello(wrong, onTheWire(t, p.Request()), agent.Public(), true, now); err == nil {
		if _, err := p.Finish(ans, now); err == nil {
			t.Fatal("the agent accepted an answer made with another key")
		}
	}
	// a changed answer (the ephemeral share, the expiry, the confirmation)
	p = start()
	_, _, ans, err := AcceptHello(kem, onTheWire(t, p.Request()), agent.Public(), true, now)
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]HelloAnswer{
		"expires": {ans.X25519, ans.MLKEM, ans.Expires + 1, ans.SID, ans.Confirm},
		"sid":     {ans.X25519, ans.MLKEM, ans.Expires, "AAAA", ans.Confirm},
		"confirm": {ans.X25519, ans.MLKEM, ans.Expires, ans.SID, b64.EncodeToString(make([]byte, 32))},
	} {
		if _, err := p.Finish(bad, now); err == nil {
			t.Fatalf("a changed %s was accepted", name)
		}
	}
	if _, err := p.Finish(ans, now); err != nil {
		t.Fatalf("the true answer: %v", err)
	}
}

// Forward secrecy, as far as a test can say it: two hellos to the same static key share no session key, and the
// session key is not what the static secrets alone give (the early key is).
func TestHelloKeysDiffer(t *testing.T) {
	agent, kem := helloPair(t, true)
	now := time.Now()
	ids := map[string]bool{}
	for i := 0; i < 3; i++ {
		p, _ := StartHello(agent, "https://agent.example/doc", "k1", kem.Public(), true, now)
		biz, early, ans, err := AcceptHello(kem, onTheWire(t, p.Request()), agent.Public(), true, now)
		if err != nil {
			t.Fatal(err)
		}
		sess, err := p.Finish(ans, now)
		if err != nil {
			t.Fatal(err)
		}
		if ids[sess.ID] || ids[early.ID] || sess.ID == early.ID || biz.ID != sess.ID {
			t.Fatal("session ids repeat or collide")
		}
		ids[sess.ID], ids[early.ID] = true, true
		if string(sess.sendKey) == string(p.Early().sendKey) {
			t.Fatal("the session key is the early key")
		}
	}
}
