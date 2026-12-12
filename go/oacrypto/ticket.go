package oacrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Session tickets and sealed references (spec §4.8, §4.7.1): a business that keeps nothing per agent.
//
// The session's own state (its id, its two keys, its agent, its expiry) travels with the agent, sealed with
// AES-256-GCM under a key the business derives for each day from its identity seed. Any instance of the business that
// holds the same identity opens it: no session store, no lookup, no new secret to configure. The same day key seals a
// verified identity into the reference the business gives back for it. TLS 1.3 resumption does the same at the web's
// largest sites (RFC 8446 §4.6.1, RFC 5077).
//
// Wire form: "t1.<day>.<base64url(nonce ‖ ciphertext)>" for a ticket, "r1.<day>.<…>" for a reference; <day> is the
// UTC day number since 1970-01-01. Today's key and yesterday's are taken (a session lives at most a day).

// ErrTicket is a ticket or reference that is not this business's, was changed, or is too old.
var ErrTicket = errors.New("oacrypto: ticket refused")

func dayOf(t time.Time) int64 { return t.UTC().Unix() / 86400 }

// TicketKey is the business's ticket key for a day: HKDF-SHA256 of its identity seed.
func TicketKey(seed []byte, day int64) ([]byte, error) {
	return hkdf.Key(sha256.New, seed, []byte("dcp1 ticket"), "day:"+strconv.FormatInt(day, 10), 32)
}

type ticketBody struct {
	Agent   string `json:"agent"`
	Expires int64  `json:"exp"`
	ID      string `json:"id,omitempty"`
	Recv    string `json:"recv,omitempty"`
	Send    string `json:"send,omitempty"`
	Claims  string `json:"claims,omitempty"` // a reference: the identity's exact bytes
}

// Tickets seals and opens a business's tickets and references; it keeps two days' keys, so a busy server derives a
// key once a day, not once a request.
type Tickets struct {
	Seed []byte
	mu   sync.Mutex
	keys [2]struct {
		day  int64
		aead cipher.AEAD
	}
}

func (t *Tickets) aead(day int64) (cipher.AEAD, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	slot := &t.keys[day&1]
	if slot.aead != nil && slot.day == day {
		return slot.aead, nil
	}
	k, err := TicketKey(t.Seed, day)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	slot.day, slot.aead = day, a
	return a, nil
}

func (t *Tickets) seal(kind string, b ticketBody, now time.Time) (string, error) {
	day := dayOf(now)
	a, err := t.aead(day)
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	d := strconv.FormatInt(day, 10)
	return kind + "." + d + "." + b64.EncodeToString(a.Seal(nonce, nonce, plain, []byte("dcp1 "+kind+"\n"+d))), nil
}

func (t *Tickets) open(kind, s string, now time.Time) (ticketBody, error) {
	var b ticketBody
	parts := strings.SplitN(s, ".", 3)
	if len(parts) != 3 || parts[0] != kind || len(s) > 4096 {
		return b, ErrTicket
	}
	day, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || (day != dayOf(now) && day != dayOf(now)-1) {
		return b, ErrTicket
	}
	a, err := t.aead(day)
	if err != nil {
		return b, ErrTicket
	}
	raw, err := b64.DecodeString(parts[2])
	if err != nil || len(raw) < a.NonceSize()+a.Overhead() {
		return b, ErrTicket
	}
	plain, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], []byte("dcp1 "+kind+"\n"+parts[1]))
	if err != nil || json.Unmarshal(plain, &b) != nil || b.Expires <= now.Unix() {
		return b, ErrTicket
	}
	return b, nil
}

// SealTicket is the session's state for its agent to carry.
func (t *Tickets) SealTicket(st Stored, agent string, now time.Time) (string, error) {
	return t.seal("t1", ticketBody{Agent: agent, Expires: st.Expires, ID: st.ID, Recv: st.Recv, Send: st.Send}, now)
}

// OpenTicket gives back a ticket's session and agent.
func (t *Tickets) OpenTicket(s string, now time.Time) (Stored, string, error) {
	b, err := t.open("t1", s, now)
	if err != nil || b.ID == "" {
		return Stored{}, "", ErrTicket
	}
	return Stored{ID: b.ID, Expires: b.Expires, Send: b.Send, Recv: b.Recv}, b.Agent, nil
}

// SealRef is a verified identity (its exact bytes) sealed for the agent that presented it, until it expires.
func (t *Tickets) SealRef(agent string, claims []byte, exp int64, now time.Time) (string, error) {
	return t.seal("r1", ticketBody{Agent: agent, Expires: exp, Claims: string(claims)}, now)
}

// OpenRef gives back the identity a reference seals, when it was sealed for this agent.
func (t *Tickets) OpenRef(s, agent string, now time.Time) ([]byte, error) {
	b, err := t.open("r1", s, now)
	if err != nil || b.Agent != agent || b.Claims == "" {
		return nil, ErrTicket
	}
	return []byte(b.Claims), nil
}
