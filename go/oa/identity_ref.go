package oa

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"
)

// Identity by reference (1.1, spec §4.7.1). A person's signed identity is a hybrid signature of about 4.4 kB on the
// wire, and until 1.1 it travelled and was verified on every private call. Now the business verifies it once, keeps
// it until it expires, and answers with a short reference; the agent sends the reference on its next calls. The
// reference is bound to the agent that presented the identity (only that agent's sealed sessions may use it) and
// dies with the identity. A business that does not hold it answers CodeIdentityUnknown and the agent sends the full
// identity again, so a restart or another instance costs one retry and never a wrong answer.

// IdentityRef is the reference of a signed identity: 16 bytes of the SHA-256 of its exact bytes, base64url.
func IdentityRef(claims []byte) string {
	h := sha256.Sum256(claims)
	return base64.RawURLEncoding.EncodeToString(h[:16])
}

type identityRef struct {
	Ref string `json:"ref"`
}

// refOf is the reference in an identity meta that carries no signed claims, "" for a full identity.
func refOf(meta json.RawMessage) string {
	var x struct {
		Ref string `json:"ref"`
		Sig string `json:"sig"`
	}
	if json.Unmarshal(meta, &x) != nil || x.Sig != "" {
		return ""
	}
	return x.Ref
}

type heldIdentity struct {
	claims Claims
	until  time.Time
}

// identities is what a server holds: verified identities by agent and reference, until each expires.
type identities struct {
	mu   sync.Mutex
	held map[string]heldIdentity
}

const maxHeldIdentities = 200_000

func (i *identities) get(agent, ref string, now time.Time) (*Claims, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	h, ok := i.held[agent+"\x00"+ref]
	if !ok {
		return nil, false
	}
	if !now.Before(h.until) {
		delete(i.held, agent+"\x00"+ref)
		return nil, false
	}
	c := h.claims
	return &c, true
}

func (i *identities) put(agent, ref string, c *Claims, now time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.held == nil {
		i.held = map[string]heldIdentity{}
	}
	if len(i.held) >= maxHeldIdentities {
		for k, h := range i.held { // drop the expired; when none are, start over (a miss costs one retry)
			if !now.Before(h.until) {
				delete(i.held, k)
			}
		}
		if len(i.held) >= maxHeldIdentities {
			i.held = map[string]heldIdentity{}
		}
	}
	i.held[agent+"\x00"+ref] = heldIdentity{*c, time.Unix(c.Exp, 0)}
}
