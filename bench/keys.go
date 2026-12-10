// Bench-only keys from fixed seeds (never used anywhere else), so the store process and the harness agree on every
// key without passing secrets around. Each protocol gets its own key kind, as its spec asks.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"net/url"
)

func seed(label string, n int) []byte {
	out := []byte{}
	for i := 0; len(out) < n; i++ {
		h := sha256.Sum256([]byte{byte(i)})
		h = sha256.Sum256(append([]byte(label), h[:]...))
		out = append(out, h[:]...)
	}
	return out[:n]
}

func es256(label string) *ecdsa.PrivateKey {
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), seed(label, 32))
	if err != nil {
		panic(err)
	}
	return k
}

const acpWebhookSecret = "whsec_bench_only_0123456789abcdef"
const acpBearer = "acp_bench_only_token"

func hostOf(origin string) string {
	u, err := url.Parse(origin)
	if err != nil {
		return origin
	}
	return u.Host
}
