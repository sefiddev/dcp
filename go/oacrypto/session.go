package oacrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Session timing (spec §4.3, §4.5).
const (
	MaxSkew       = 300 * time.Second
	ReplayWindow  = 600 * time.Second
	SessionMaxAge = 24 * time.Hour
)

// Errors a handshake or a sealed message can end in.
var (
	ErrDowngrade = errors.New("oacrypto: classic session refused, both sides can do post-quantum")
	ErrPQNeeded  = errors.New("oacrypto: post-quantum required but a side has no post-quantum key")
	ErrStale     = errors.New("oacrypto: time too far off")
	ErrReplay    = errors.New("oacrypto: message seen before")
	ErrExpired   = errors.New("oacrypto: session expired")
	ErrOpen      = errors.New("oacrypto: message does not open")
)

// NeedHybrid is the downgrade guard (spec §4.4): whether this pair must use a hybrid session. pq is a party's
// discovery value: "required", "preferred" or "none"; hybrid tells whether it published a hybrid key.
func NeedHybrid(selfPQ string, selfHybrid bool, peerPQ string, peerHybrid bool) (bool, error) {
	both := selfHybrid && peerHybrid
	if selfPQ == "required" || peerPQ == "required" {
		if !both {
			return false, ErrPQNeeded
		}
		return true, nil
	}
	return both && selfPQ != "none" && peerPQ != "none", nil
}

// OpenRequest is oa/session.open (spec §4.3).
type OpenRequest struct {
	Agent  string `json:"agent"`
	KID    string `json:"kid"`
	Alg    string `json:"alg"`
	X25519 string `json:"x25519"`
	MLKEM  string `json:"mlkem,omitempty"`
	Nonce  string `json:"nonce"`
	Time   int64  `json:"time"`
	Sig    string `json:"sig,omitempty"`

	signed []byte // the exact bytes the sender signed, when read from the wire
}

// ParseOpenRequest reads oa/session.open params, keeping the signed bytes over every field the sender sent.
func ParseOpenRequest(raw []byte) (OpenRequest, error) {
	var r OpenRequest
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

// OpenAnswer is the business's answer to oa/session.open.
type OpenAnswer struct {
	SID     string `json:"sid"`
	Expires int64  `json:"expires"`
	Sig     string `json:"sig"`
}

func (r OpenRequest) signedBytes() ([]byte, error) {
	if r.signed != nil {
		return r.signed, nil
	}
	r.Sig = ""
	return CanonicalOf(r)
}

// Pending is the agent's half of a handshake, waiting for the business's answer.
type Pending struct {
	req        OpenRequest
	transcript []byte
	prk        []byte
}

// Request is what to send as oa/session.open.
func (p *Pending) Request() OpenRequest { return p.req }

// OpenSession starts a handshake from the agent to a business's published session key. hybrid comes from NeedHybrid.
func OpenSession(agent *Identity, agentURL, kid string, peer PublicKEM, hybrid bool, now time.Time) (*Pending, error) {
	if hybrid && !peer.Hybrid() {
		return nil, ErrPQNeeded
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	sx, err := eph.ECDH(peer.x)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	req := OpenRequest{Agent: agentURL, KID: kid, Alg: KEMClassic, X25519: b64.EncodeToString(eph.PublicKey().Bytes()), Nonce: b64.EncodeToString(nonce), Time: now.Unix()}
	ikm := sx
	if hybrid {
		sm, ct := peer.ml.Encapsulate()
		req.Alg, req.MLKEM = KEMHybrid, b64.EncodeToString(ct)
		ikm = append(append([]byte{}, sx...), sm...)
	}
	signed, err := req.signedBytes()
	if err != nil {
		return nil, err
	}
	if req.Sig, err = agent.Sign(PurposeSession, signed); err != nil {
		return nil, err
	}
	sum := sha512.Sum384(signed)
	prk, err := hkdf.Extract(sha512.New384, ikm, nonce)
	if err != nil {
		return nil, err
	}
	return &Pending{req: req, transcript: sum[:], prk: prk}, nil
}

// Finish checks the business's answer and gives the agent's session.
func (p *Pending) Finish(ans OpenAnswer, business PublicIdentity, now time.Time) (*Session, error) {
	sid, ab, ba, err := derive(p.prk, p.transcript)
	if err != nil {
		return nil, err
	}
	if ans.SID != sid {
		return nil, ErrBadSignature
	}
	if err := business.Verify(PurposeSession, append([]byte(sid), p.transcript...), ans.Sig); err != nil {
		return nil, err
	}
	return newSession(sid, ab, ba, time.Unix(ans.Expires, 0), now)
}

// AcceptSession is the business's side of oa/session.open. mustHybrid comes from NeedHybrid with the agent's
// published discovery values; agent is the agent's pinned or freshly verified signing key.
func AcceptSession(self *Identity, kem *KEMKey, req OpenRequest, agent PublicIdentity, mustHybrid bool, now time.Time) (*Session, OpenAnswer, error) {
	if d := now.Sub(time.Unix(req.Time, 0)); d > MaxSkew || d < -MaxSkew {
		return nil, OpenAnswer{}, ErrStale
	}
	signed, err := req.signedBytes()
	if err != nil {
		return nil, OpenAnswer{}, err
	}
	if err := agent.Verify(PurposeSession, signed, req.Sig); err != nil {
		return nil, OpenAnswer{}, err
	}
	if req.Alg == KEMClassic && mustHybrid {
		return nil, OpenAnswer{}, ErrDowngrade
	}
	ephRaw, err := b64.DecodeString(req.X25519)
	if err != nil {
		return nil, OpenAnswer{}, ErrOpen
	}
	eph, err := ecdh.X25519().NewPublicKey(ephRaw)
	if err != nil {
		return nil, OpenAnswer{}, ErrOpen
	}
	sx, err := kem.x.ECDH(eph)
	if err != nil {
		return nil, OpenAnswer{}, ErrOpen
	}
	ikm := sx
	switch req.Alg {
	case KEMClassic:
	case KEMHybrid:
		if kem.ml == nil {
			return nil, OpenAnswer{}, ErrPQNeeded
		}
		ct, err := b64.DecodeString(req.MLKEM)
		if err != nil {
			return nil, OpenAnswer{}, ErrOpen
		}
		sm, err := kem.ml.Decapsulate(ct)
		if err != nil {
			return nil, OpenAnswer{}, ErrOpen
		}
		ikm = append(append([]byte{}, sx...), sm...)
	default:
		return nil, OpenAnswer{}, fmt.Errorf("oacrypto: unknown kem alg %q", req.Alg)
	}
	nonce, err := b64.DecodeString(req.Nonce)
	if err != nil || len(nonce) != 32 {
		return nil, OpenAnswer{}, ErrOpen
	}
	sum := sha512.Sum384(signed)
	prk, err := hkdf.Extract(sha512.New384, ikm, nonce)
	if err != nil {
		return nil, OpenAnswer{}, err
	}
	sid, ab, ba, err := derive(prk, sum[:])
	if err != nil {
		return nil, OpenAnswer{}, err
	}
	expires := now.Add(SessionMaxAge)
	sig, err := self.Sign(PurposeSession, append([]byte(sid), sum[:]...))
	if err != nil {
		return nil, OpenAnswer{}, err
	}
	// the business sends with b->a and receives with a->b
	s, err := newSession(sid, ba, ab, expires, now)
	if err != nil {
		return nil, OpenAnswer{}, err
	}
	return s, OpenAnswer{SID: sid, Expires: expires.Unix(), Sig: sig}, nil
}

func derive(prk, transcript []byte) (sid string, ab, ba []byte, err error) {
	info := func(label string) string { return label + string(transcript) }
	if ab, err = hkdf.Expand(sha512.New384, prk, info("oa1 a->b"), 32); err != nil {
		return
	}
	if ba, err = hkdf.Expand(sha512.New384, prk, info("oa1 b->a"), 32); err != nil {
		return
	}
	raw, err := hkdf.Expand(sha512.New384, prk, info("oa1 sid"), 16)
	if err != nil {
		return
	}
	return b64.EncodeToString(raw), ab, ba, nil
}

// Session seals and opens messages in one direction each (spec §4.5).
type Session struct {
	ID         string
	Expires    time.Time
	sendKey    []byte
	recvKey    []byte
	send, recv cipher.AEAD
}

func newSession(sid string, sendKey, recvKey []byte, expires, now time.Time) (*Session, error) {
	if !expires.After(now) {
		return nil, ErrExpired
	}
	if expires.Sub(now) > SessionMaxAge+MaxSkew {
		expires = now.Add(SessionMaxAge)
	}
	s := &Session{ID: sid, Expires: expires, sendKey: sendKey, recvKey: recvKey}
	var err error
	if s.send, err = gcm(sendKey); err != nil {
		return nil, err
	}
	if s.recv, err = gcm(recvKey); err != nil {
		return nil, err
	}
	return s, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Stored is a session in a form a server can keep (in Redis or a database) and load on any of its instances.
type Stored struct {
	ID      string `json:"id"`
	Expires int64  `json:"expires"`
	Send    string `json:"send"`
	Recv    string `json:"recv"`
}

// Store is the session's secret state; keep it like a password.
func (s *Session) Store() Stored {
	return Stored{ID: s.ID, Expires: s.Expires.Unix(), Send: b64.EncodeToString(s.sendKey), Recv: b64.EncodeToString(s.recvKey)}
}

// Load rebuilds a stored session.
func Load(st Stored, now time.Time) (*Session, error) {
	send, err1 := b64.DecodeString(st.Send)
	recv, err2 := b64.DecodeString(st.Recv)
	if err1 != nil || err2 != nil || len(send) != 32 || len(recv) != 32 {
		return nil, errors.New("oacrypto: bad stored session")
	}
	return newSession(st.ID, send, recv, time.Unix(st.Expires, 0), now)
}

func aad(sid string, t int64, method, path string) []byte {
	return []byte("oa1\n" + sid + "\n" + strconv.FormatInt(t, 10) + "\n" + method + "\n" + path)
}

// Sealed is one sealed message: its headers (OA-Session, OA-Nonce, OA-Time) and its body.
type Sealed struct {
	Session string
	Nonce   string
	Time    int64
	Body    []byte
}

// Seal protects a message (the JSON-RPC body) sent on method and path.
func (s *Session) Seal(method, path string, plaintext []byte, now time.Time) (Sealed, error) {
	if !now.Before(s.Expires) {
		return Sealed{}, ErrExpired
	}
	nonce := make([]byte, s.send.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	t := now.Unix()
	return Sealed{Session: s.ID, Nonce: b64.EncodeToString(nonce), Time: t, Body: s.send.Seal(nil, nonce, plaintext, aad(s.ID, t, method, path))}, nil
}

// ReplayGuard remembers (session, nonce) pairs for the replay window; Seen reports true when the pair was seen.
// A server with several instances uses a shared one (Redis SET NX with expiry).
type ReplayGuard interface {
	Seen(sid, nonce string, ttl time.Duration) bool
}

// Open checks and opens a sealed message received on method and path.
func (s *Session) Open(method, path string, m Sealed, guard ReplayGuard, now time.Time) ([]byte, error) {
	if m.Session != s.ID {
		return nil, ErrOpen
	}
	if !now.Before(s.Expires) {
		return nil, ErrExpired
	}
	if d := now.Sub(time.Unix(m.Time, 0)); d > MaxSkew || d < -MaxSkew {
		return nil, ErrStale
	}
	nonce, err := b64.DecodeString(m.Nonce)
	if err != nil || len(nonce) != s.recv.NonceSize() {
		return nil, ErrOpen
	}
	plain, err := s.recv.Open(nil, nonce, m.Body, aad(s.ID, m.Time, method, path))
	if err != nil {
		return nil, ErrOpen
	}
	// counted only once it opened, so a forged message cannot burn a real nonce
	if guard != nil && guard.Seen(s.ID, m.Nonce, ReplayWindow) {
		return nil, ErrReplay
	}
	return plain, nil
}

// MemoryGuard is an in-process ReplayGuard, for one-instance servers and tests. It keeps two generations of pairs,
// each one window long, and drops the older at each turn: O(1) per message at any rate (until 2026-12-12 it swept
// the whole map on every message once it held 100,000 pairs, about a millisecond each at 20,000 messages a second).
type MemoryGuard struct {
	mu        sync.Mutex
	cur, prev map[string]struct{}
	turned    time.Time
	window    time.Duration
}

// Seen records the pair and reports whether it was already there. A pair is remembered for at least ttl and at most
// twice ttl.
func (g *MemoryGuard) Seen(sid, nonce string, ttl time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.cur == nil || ttl > g.window {
		if g.cur == nil {
			g.cur, g.prev = map[string]struct{}{}, map[string]struct{}{}
		}
		g.window, g.turned = max(g.window, ttl), now
	}
	if now.Sub(g.turned) >= g.window {
		g.prev, g.cur, g.turned = g.cur, make(map[string]struct{}, len(g.cur)), now
	}
	k := sid + "\x00" + nonce
	if _, ok := g.cur[k]; ok {
		return true
	}
	if _, ok := g.prev[k]; ok {
		return true
	}
	g.cur[k] = struct{}{}
	return false
}

// Len is how many pairs it holds now (for measuring what remembering costs).
func (g *MemoryGuard) Len() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.cur) + len(g.prev)
}

// MarshalRequest is the request as sent on the wire (JSON).
func (r OpenRequest) MarshalRequest() ([]byte, error) { return json.Marshal(r) }
