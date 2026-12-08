package oacrypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func mustID(t *testing.T, hybrid bool) *Identity {
	t.Helper()
	id, err := NewIdentity(hybrid)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustKEM(t *testing.T, hybrid bool) *KEMKey {
	t.Helper()
	k, err := NewKEMKey(hybrid)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSignVerify(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		id := mustID(t, hybrid)
		pub, err := ParsePublicIdentity(id.Public().Alg, id.Public().Encode())
		if err != nil {
			t.Fatal(err)
		}
		sig, err := id.Sign(PurposeDiscovery, []byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		if hybrid != strings.HasPrefix(sig, "oa1.") {
			t.Fatalf("hybrid=%v sig prefix %q", hybrid, sig[:5])
		}
		if err := pub.Verify(PurposeDiscovery, []byte("hello"), sig); err != nil {
			t.Fatalf("hybrid=%v: %v", hybrid, err)
		}
		if pub.Verify(PurposeDiscovery, []byte("hellO"), sig) == nil {
			t.Fatal("changed payload verified")
		}
		if pub.Verify(PurposeSession, []byte("hello"), sig) == nil {
			t.Fatal("other purpose verified")
		}
	}
}

func TestSeedRoundTrip(t *testing.T) {
	id := mustID(t, true)
	back, err := IdentityFromSeed(id.Seed())
	if err != nil {
		t.Fatal(err)
	}
	if back.Public().Encode() != id.Public().Encode() {
		t.Fatal("identity seed lost the key")
	}
	k := mustKEM(t, true)
	kb, err := KEMKeyFromSeed(k.Seed())
	if err != nil {
		t.Fatal(err)
	}
	if kb.Public().Encode() != k.Public().Encode() {
		t.Fatal("kem seed lost the key")
	}
}

// A hybrid key never takes a classic signature, even a valid Ed25519 one from the same key.
func TestHybridRefusesClassic(t *testing.T) {
	id := mustID(t, true)
	sig, _ := id.Sign(PurposeNotice, []byte("x"))
	ed := strings.Split(sig, ".")[1]
	if err := id.Public().Verify(PurposeNotice, []byte("x"), "oa1c."+ed); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("classic half accepted: %v", err)
	}
	// and a broken ML-DSA half fails even with a good Ed25519 half
	parts := strings.Split(sig, ".")
	other, _ := mustID(t, true).Sign(PurposeNotice, []byte("x"))
	forged := parts[0] + "." + parts[1] + "." + strings.Split(other, ".")[2]
	if id.Public().Verify(PurposeNotice, []byte("x"), forged) == nil {
		t.Fatal("foreign ml-dsa half accepted")
	}
}

func TestNeedHybrid(t *testing.T) {
	cases := []struct {
		a     string
		ah    bool
		b     string
		bh    bool
		want  bool
		isErr bool
	}{
		{"preferred", true, "preferred", true, true, false},
		{"preferred", true, "preferred", false, false, false},
		{"none", true, "preferred", true, false, false},
		{"required", true, "preferred", true, true, false},
		{"required", true, "none", false, false, true},
		{"preferred", false, "required", true, false, true},
	}
	for i, c := range cases {
		got, err := NeedHybrid(c.a, c.ah, c.b, c.bh)
		if (err != nil) != c.isErr || got != c.want {
			t.Errorf("case %d: got %v %v", i, got, err)
		}
	}
}

func handshake(t *testing.T, hybrid bool) (agent, biz *Session) {
	t.Helper()
	now := time.Now()
	aID, bID, bKEM := mustID(t, hybrid), mustID(t, hybrid), mustKEM(t, hybrid)
	p, err := OpenSession(aID, "https://agent.example", "k1", bKEM.Public(), hybrid, now)
	if err != nil {
		t.Fatal(err)
	}
	bs, ans, err := AcceptSession(bID, bKEM, p.Request(), aID.Public(), hybrid, now)
	if err != nil {
		t.Fatal(err)
	}
	as, err := p.Finish(ans, bID.Public(), now)
	if err != nil {
		t.Fatal(err)
	}
	if as.ID != bs.ID {
		t.Fatal("session ids differ")
	}
	return as, bs
}

func TestSessionBothWays(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		a, b := handshake(t, hybrid)
		now := time.Now()
		g := &MemoryGuard{}
		m, err := a.Seal("POST", "/oa", []byte(`{"q":1}`), now)
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Open("POST", "/oa", m, g, now)
		if err != nil || string(got) != `{"q":1}` {
			t.Fatalf("hybrid=%v open: %q %v", hybrid, got, err)
		}
		r, _ := b.Seal("POST", "/oa", []byte("ok"), now)
		if back, err := a.Open("POST", "/oa", r, &MemoryGuard{}, now); err != nil || string(back) != "ok" {
			t.Fatalf("answer: %v", err)
		}
		// a message never opens with its own sender's receive key (directions are apart)
		if _, err := a.Open("POST", "/oa", m, nil, now); err == nil {
			t.Fatal("reflected message opened")
		}
	}
}

func TestSealRefusals(t *testing.T) {
	a, b := handshake(t, true)
	now := time.Now()
	g := &MemoryGuard{}
	m, _ := a.Seal("POST", "/oa", []byte("pay 10"), now)

	if _, err := b.Open("POST", "/other", m, g, now); !errors.Is(err, ErrOpen) {
		t.Fatalf("other path: %v", err)
	}
	bad := m
	bad.Body = bytes.Clone(m.Body)
	bad.Body[0] ^= 1
	if _, err := b.Open("POST", "/oa", bad, g, now); !errors.Is(err, ErrOpen) {
		t.Fatalf("tampered: %v", err)
	}
	moved := m
	moved.Time++
	if _, err := b.Open("POST", "/oa", moved, g, now); !errors.Is(err, ErrOpen) {
		t.Fatalf("time moved: %v", err)
	}
	// the forgeries above did not burn the real nonce
	if _, err := b.Open("POST", "/oa", m, g, now); err != nil {
		t.Fatalf("real message after forgeries: %v", err)
	}
	if _, err := b.Open("POST", "/oa", m, g, now); !errors.Is(err, ErrReplay) {
		t.Fatalf("replay: %v", err)
	}
	if _, err := b.Open("POST", "/oa", m, g, now.Add(MaxSkew+time.Second)); !errors.Is(err, ErrStale) {
		t.Fatalf("stale: %v", err)
	}
	if _, err := b.Open("POST", "/oa", m, g, now.Add(SessionMaxAge+time.Hour)); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestDowngradeRefused(t *testing.T) {
	now := time.Now()
	aID, bID, bKEM := mustID(t, true), mustID(t, true), mustKEM(t, true)
	// an attacker-chosen classic open toward a business that must go hybrid
	p, err := OpenSession(aID, "https://agent.example", "k1", bKEM.Public(), false, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := AcceptSession(bID, bKEM, p.Request(), aID.Public(), true, now); !errors.Is(err, ErrDowngrade) {
		t.Fatalf("downgrade: %v", err)
	}
	// and the alg cannot be flipped after signing
	req := p.Request()
	req.Alg = KEMHybrid
	if _, _, err := AcceptSession(bID, bKEM, req, aID.Public(), false, now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("flipped alg: %v", err)
	}
}

func TestHandshakeRefusals(t *testing.T) {
	now := time.Now()
	aID, bID, bKEM := mustID(t, true), mustID(t, true), mustKEM(t, true)
	p, _ := OpenSession(aID, "https://agent.example", "k1", bKEM.Public(), true, now)
	if _, _, err := AcceptSession(bID, bKEM, p.Request(), aID.Public(), true, now.Add(10*time.Minute)); !errors.Is(err, ErrStale) {
		t.Fatalf("old open: %v", err)
	}
	if _, _, err := AcceptSession(bID, bKEM, p.Request(), mustID(t, true).Public(), true, now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("wrong agent key: %v", err)
	}
	_, ans, err := AcceptSession(bID, bKEM, p.Request(), aID.Public(), true, now)
	if err != nil {
		t.Fatal(err)
	}
	// an answer signed by someone else is refused
	if _, err := p.Finish(ans, mustID(t, true).Public(), now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("foreign answer: %v", err)
	}
	// a classic-only business cannot be asked for hybrid
	if _, err := OpenSession(aID, "a", "k", mustKEM(t, false).Public(), true, now); !errors.Is(err, ErrPQNeeded) {
		t.Fatalf("pq to classic: %v", err)
	}
}

func TestStoredSession(t *testing.T) {
	a, b := handshake(t, true)
	now := time.Now()
	b2, err := Load(b.Store(), now)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := a.Seal("POST", "/oa", []byte("hi"), now)
	if got, err := b2.Open("POST", "/oa", m, nil, now); err != nil || string(got) != "hi" {
		t.Fatalf("loaded session: %v", err)
	}
}

func TestCanonical(t *testing.T) {
	cases := map[string]string{
		`{"b":2,"a":1}`:                       `{"a":1,"b":2}`,
		`{"a":[3,{"z":1,"y":null}],"€":true}`: `{"a":[3,{"y":null,"z":1}],"€":true}`,
		`1.0`:                                 `1`,
		`1e21`:                                `1e+21`,
		`0.000001`:                            `0.000001`,
		`1e-7`:                                `1e-7`,
		`-0`:                                  `0`,
		`"é\n\u001f"`:                         "\"é\\n\\u001f\"",
		` { "x" : "a/b" } `:                   `{"x":"a/b"}`,
		`123456789012345680000`:               `123456789012345680000`,
	}
	for in, want := range cases {
		got, err := Canonical([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if string(got) != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
	// UTF-16 key order: U+10000 (surrogates D800...) sorts before U+FFFD
	got, _ := Canonical([]byte(`{"�":1,"𐀀":2}`))
	if string(got) != `{"𐀀":2,"`+"�"+`":1}` {
		t.Errorf("utf16 order: %s", got)
	}
}

func FuzzCanonical(f *testing.F) {
	for _, s := range []string{`{}`, `[1,2]`, `{"a":{"b":[null,true,1.5]}}`, `"x"`, `1e300`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		once, err := Canonical(in)
		if err != nil {
			return
		}
		twice, err := Canonical(once)
		if err != nil || !bytes.Equal(once, twice) {
			t.Fatalf("not stable: %s -> %s (%v)", once, twice, err)
		}
	})
}

func FuzzOpen(f *testing.F) {
	f.Add([]byte("body"), "nonce", int64(0))
	a, b := func() (*Session, *Session) {
		now := time.Now()
		aID, _ := NewIdentity(false)
		bID, _ := NewIdentity(false)
		k, _ := NewKEMKey(false)
		p, _ := OpenSession(aID, "a", "k", k.Public(), false, now)
		bs, ans, _ := AcceptSession(bID, k, p.Request(), aID.Public(), false, now)
		as, _ := p.Finish(ans, bID.Public(), now)
		return as, bs
	}()
	_ = a
	f.Fuzz(func(t *testing.T, body []byte, nonce string, dt int64) {
		now := time.Now()
		if _, err := b.Open("POST", "/oa", Sealed{Session: b.ID, Nonce: nonce, Time: now.Unix() + dt%600, Body: body}, nil, now); err == nil {
			t.Fatal("random message opened")
		}
	})
}
