package oa

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// ProofLife is how long a sign-in proof holds: as long as a business keeps a person signed in on its own site.
const ProofLife = 30 * 24 * time.Hour

// IssueProof is what a business's signin.verify adds to its identity claims as "proof" (§4.7.2): its own HMAC over
// the agent and the person it just signed in, with an expiry. It keeps nothing; CheckProof reads it back.
func IssueProof(key []byte, agentURL string, c Claims, now time.Time) string {
	exp := strconv.FormatInt(now.Add(ProofLife).Unix(), 10)
	return "p1." + exp + "." + proofMAC(key, agentURL, c, exp)
}

// CheckProof says whether c.Proof is this business's proof for this agent and this sub, phone and email, unexpired.
func CheckProof(key []byte, agentURL string, c Claims, now time.Time) bool {
	parts := strings.Split(c.Proof, ".")
	if len(key) == 0 || len(parts) != 3 || parts[0] != "p1" {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(proofMAC(key, agentURL, c, parts[1])))
}

func proofMAC(key []byte, agentURL string, c Claims, exp string) string {
	m := hmac.New(sha256.New, key)
	for _, s := range []string{"dcp-proof-1", agentURL, c.Sub, c.Phone, c.Email, exp} {
		m.Write([]byte(s))
		m.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
