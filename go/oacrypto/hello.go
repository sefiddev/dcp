package oacrypto

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"time"
)

// The DCP hello (spec §13.1): one round trip to a session, with the first call inside it, forward secrecy, and
// the business proved by key confirmation instead of a signature.
//
//	agent → business   e_x, ek (ephemeral ML-KEM key), ct (to the business's static key), nonce, time, sig(agent)
//	                   [+ one request sealed under k_early]
//	business → agent   f_x, ct2 (to ek), expires, sid, confirm      [+ the answer sealed under k_ba]
//
//	secret0 = X25519(e, S_x) ‖ ss(ct)        prk0 = Extract(salt=nonce, secret0)     th0 = SHA-384(signed hello)
//	secret1 = X25519(f, e_x) ‖ ss(ct2)       prk1 = Extract(salt=prk0, secret1)      th1 = SHA-384(th0 ‖ answer)
//
// k_early comes from prk0 alone: only the holder of the business's static key can read it, but a later leak of that
// key opens it (no forward secrecy), so the first flight carries only what may be replayed or read later.
// Everything else comes from prk1, which needs both the static and the ephemeral secrets; each half is hybrid, so it
// holds while either X25519 or ML-KEM holds. confirm is a value only the holder of the static key can compute.

// PurposeHello is the signature purpose of a hello.
const PurposeHello = "hello"

// HelloRequest is the signed part of dcp/hello.
type HelloRequest struct {
	Agent  string `json:"agent"`
	KID    string `json:"kid"`
	Alg    string `json:"alg"`
	X25519 string `json:"x25519"`
	MLKEM  string `json:"mlkem,omitempty"` // the ciphertext to the business's static ML-KEM key
	EK     string `json:"ek,omitempty"`    // the agent's ephemeral ML-KEM encapsulation key
	Nonce  string `json:"nonce"`
	Time   int64  `json:"time"`
	Sig    string `json:"sig,omitempty"`

	signed []byte
}

// ParseHelloRequest reads the hello, keeping the exact bytes the sender signed.
func ParseHelloRequest(raw []byte) (HelloRequest, error) {
	var r HelloRequest
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	signed, err := CanonicalWithout(raw, "sig")
	if err != nil {
		return r, err
	}
	r.signed = signed
	return r, nil
}

func (r HelloRequest) signedBytes() ([]byte, error) {
	if r.signed != nil {
		return r.signed, nil
	}
	r.Sig = ""
	return CanonicalOf(r)
}

// HelloAnswer is the business's half.
type HelloAnswer struct {
	X25519  string `json:"x25519"`
	MLKEM   string `json:"mlkem,omitempty"` // the ciphertext to the agent's ephemeral key
	Expires int64  `json:"expires"`
	SID     string `json:"sid"`
	Confirm string `json:"confirm"`
}

// the part of the answer that enters the transcript (sid and confirm are derived from it)
func (a HelloAnswer) transcriptBytes() ([]byte, error) {
	return CanonicalOf(struct {
		X25519  string `json:"x25519"`
		MLKEM   string `json:"mlkem,omitempty"`
		Expires int64  `json:"expires"`
	}{a.X25519, a.MLKEM, a.Expires})
}

// PendingHello is the agent's half, waiting for the answer.
type PendingHello struct {
	req   HelloRequest
	th0   []byte
	prk0  []byte
	eph   *ecdh.PrivateKey
	dk    *mlkem.DecapsulationKey768
	early *Session
}

// Request is the signed hello to send.
func (p *PendingHello) Request() HelloRequest { return p.req }

// Early is the one-way session of the first flight: the agent seals one request with it.
func (p *PendingHello) Early() *Session { return p.early }

func expand(prk []byte, label string, th []byte, n int) ([]byte, error) {
	return hkdf.Expand(sha512.New384, prk, label+string(th), n)
}

func earlySession(prk0, th0 []byte, agent bool, now time.Time) (*Session, error) {
	k, err := expand(prk0, "dcp1 early", th0, 32)
	if err != nil {
		return nil, err
	}
	// nothing is ever sent back under the first flight's keys: the other direction is a key no one uses
	unused, err := expand(prk0, "dcp1 early unused", th0, 32)
	if err != nil {
		return nil, err
	}
	raw, err := expand(prk0, "dcp1 early sid", th0, 16)
	if err != nil {
		return nil, err
	}
	if agent {
		return newSession(b64.EncodeToString(raw), k, unused, now.Add(2*MaxSkew), now)
	}
	return newSession(b64.EncodeToString(raw), unused, k, now.Add(2*MaxSkew), now)
}

// StartHello begins a hello to a business's published session key. hybrid comes from NeedHybrid.
func StartHello(agent *Identity, agentURL, kid string, peer PublicKEM, hybrid bool, now time.Time) (*PendingHello, error) {
	if hybrid && !peer.Hybrid() {
		return nil, ErrPQNeeded
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	secret, err := eph.ECDH(peer.x)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	p := &PendingHello{eph: eph}
	p.req = HelloRequest{Agent: agentURL, KID: kid, Alg: KEMClassic, X25519: b64.EncodeToString(eph.PublicKey().Bytes()), Nonce: b64.EncodeToString(nonce), Time: now.Unix()}
	if hybrid {
		ss, ct := peer.ml.Encapsulate()
		if p.dk, err = mlkem.GenerateKey768(); err != nil {
			return nil, err
		}
		p.req.Alg, p.req.MLKEM, p.req.EK = KEMHybrid, b64.EncodeToString(ct), b64.EncodeToString(p.dk.EncapsulationKey().Bytes())
		secret = append(secret, ss...)
	}
	signed, err := p.req.signedBytes()
	if err != nil {
		return nil, err
	}
	if p.req.Sig, err = agent.Sign(PurposeHello, signed); err != nil {
		return nil, err
	}
	sum := sha512.Sum384(signed)
	p.th0 = sum[:]
	if p.prk0, err = hkdf.Extract(sha512.New384, secret, nonce); err != nil {
		return nil, err
	}
	if p.early, err = earlySession(p.prk0, p.th0, true, now); err != nil {
		return nil, err
	}
	return p, nil
}

func deriveHello(prk0, th0, secret1 []byte, ans HelloAnswer) (sid string, ab, ba, confirm []byte, err error) {
	at, err := ans.transcriptBytes()
	if err != nil {
		return
	}
	sum := sha512.Sum384(append(append([]byte{}, th0...), at...))
	th1 := sum[:]
	prk1, err := hkdf.Extract(sha512.New384, secret1, prk0)
	if err != nil {
		return
	}
	if ab, err = expand(prk1, "dcp1 a->b", th1, 32); err != nil {
		return
	}
	if ba, err = expand(prk1, "dcp1 b->a", th1, 32); err != nil {
		return
	}
	if confirm, err = expand(prk1, "dcp1 confirm", th1, 32); err != nil {
		return
	}
	raw, err := expand(prk1, "dcp1 sid", th1, 16)
	if err != nil {
		return
	}
	return b64.EncodeToString(raw), ab, ba, confirm, nil
}

// Finish checks the business's answer (its key confirmation) and gives the agent's session.
func (p *PendingHello) Finish(ans HelloAnswer, now time.Time) (*Session, error) {
	fRaw, err := b64.DecodeString(ans.X25519)
	if err != nil {
		return nil, ErrOpen
	}
	f, err := ecdh.X25519().NewPublicKey(fRaw)
	if err != nil {
		return nil, ErrOpen
	}
	secret, err := p.eph.ECDH(f)
	if err != nil {
		return nil, ErrOpen
	}
	if p.dk != nil {
		ct, err := b64.DecodeString(ans.MLKEM)
		if err != nil {
			return nil, ErrOpen
		}
		ss, err := p.dk.Decapsulate(ct)
		if err != nil {
			return nil, ErrOpen
		}
		secret = append(secret, ss...)
	} else if ans.MLKEM != "" {
		return nil, ErrOpen
	}
	sid, ab, ba, confirm, err := deriveHello(p.prk0, p.th0, secret, ans)
	if err != nil {
		return nil, err
	}
	got, err := b64.DecodeString(ans.Confirm)
	if err != nil || subtle.ConstantTimeCompare(got, confirm) != 1 || ans.SID != sid {
		return nil, ErrBadSignature // the answer did not come from the holder of the business's session key
	}
	return newSession(sid, ab, ba, time.Unix(ans.Expires, 0), now)
}

// AcceptHello is the business's side: its session, the first flight's one-way session (to open an early request),
// and the answer. agent is the agent's pinned signing key; mustHybrid comes from NeedHybrid.
func AcceptHello(kem *KEMKey, req HelloRequest, agent PublicIdentity, mustHybrid bool, now time.Time) (sess, early *Session, ans HelloAnswer, err error) {
	fail := func(e error) (*Session, *Session, HelloAnswer, error) { return nil, nil, HelloAnswer{}, e }
	if d := now.Sub(time.Unix(req.Time, 0)); d > MaxSkew || d < -MaxSkew {
		return fail(ErrStale)
	}
	signed, err := req.signedBytes()
	if err != nil {
		return fail(err)
	}
	if err := agent.Verify(PurposeHello, signed, req.Sig); err != nil {
		return fail(err)
	}
	if req.Alg == KEMClassic && mustHybrid {
		return fail(ErrDowngrade)
	}
	eRaw, err := b64.DecodeString(req.X25519)
	if err != nil {
		return fail(ErrOpen)
	}
	e, err := ecdh.X25519().NewPublicKey(eRaw)
	if err != nil {
		return fail(ErrOpen)
	}
	secret0, err := kem.x.ECDH(e)
	if err != nil {
		return fail(ErrOpen)
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return fail(err)
	}
	secret1, err := eph.ECDH(e)
	if err != nil {
		return fail(ErrOpen)
	}
	ans = HelloAnswer{X25519: b64.EncodeToString(eph.PublicKey().Bytes()), Expires: now.Add(SessionMaxAge).Unix()}
	switch req.Alg {
	case KEMClassic:
		if req.MLKEM != "" || req.EK != "" {
			return fail(ErrOpen)
		}
	case KEMHybrid:
		if kem.ml == nil {
			return fail(ErrPQNeeded)
		}
		ct, err := b64.DecodeString(req.MLKEM)
		if err != nil {
			return fail(ErrOpen)
		}
		ss, err := kem.ml.Decapsulate(ct)
		if err != nil {
			return fail(ErrOpen)
		}
		secret0 = append(secret0, ss...)
		ekRaw, err := b64.DecodeString(req.EK)
		if err != nil {
			return fail(ErrOpen)
		}
		ek, err := mlkem.NewEncapsulationKey768(ekRaw)
		if err != nil {
			return fail(ErrOpen)
		}
		ss2, ct2 := ek.Encapsulate()
		secret1 = append(secret1, ss2...)
		ans.MLKEM = b64.EncodeToString(ct2)
	default:
		return fail(fmt.Errorf("oacrypto: unknown kem alg %q", req.Alg))
	}
	nonce, err := b64.DecodeString(req.Nonce)
	if err != nil || len(nonce) != 32 {
		return fail(ErrOpen)
	}
	sum := sha512.Sum384(signed)
	th0 := sum[:]
	prk0, err := hkdf.Extract(sha512.New384, secret0, nonce)
	if err != nil {
		return fail(err)
	}
	if early, err = earlySession(prk0, th0, false, now); err != nil {
		return fail(err)
	}
	sid, ab, ba, confirm, err := deriveHello(prk0, th0, secret1, ans)
	if err != nil {
		return fail(err)
	}
	ans.SID, ans.Confirm = sid, b64.EncodeToString(confirm)
	// the business sends with b->a and receives with a->b
	if sess, err = newSession(sid, ba, ab, time.Unix(ans.Expires, 0), now); err != nil {
		return fail(err)
	}
	return sess, early, ans, nil
}
