package oa

import (
	"testing"
	"time"
)

// bug 110: a business can tell a person it signed in from one an agent only names
func TestProof(t *testing.T) {
	key, now := []byte("k-0123456789abcdef"), time.Now()
	c := Claims{Sub: "u-1", Phone: "09120000000"}
	c.Proof = IssueProof(key, "https://agent.example/oa.json", c, now)
	if !CheckProof(key, "https://agent.example/oa.json", c, now) {
		t.Fatal("own proof refused")
	}
	other := c
	other.Phone = "09130000000"
	if CheckProof(key, "https://agent.example/oa.json", other, now) {
		t.Fatal("a proof moved to another person")
	}
	if CheckProof(key, "https://other.example/oa.json", c, now) {
		t.Fatal("a proof moved to another agent")
	}
	if CheckProof([]byte("another-key-000000"), "https://agent.example/oa.json", c, now) {
		t.Fatal("another business's proof")
	}
	if CheckProof(key, "https://agent.example/oa.json", c, now.Add(ProofLife+time.Hour)) {
		t.Fatal("an old proof")
	}
}
