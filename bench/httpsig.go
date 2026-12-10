// RFC 9421 HTTP Message Signatures and RFC 9530 Content-Digest, as UCP requires them (ucp.dev/latest/specification/
// signatures/: ES256 with raw r||s, covered components @method @authority @path content-digest content-type ucp-agent
// idempotency-key, keyid in Signature-Input). Used for UCP's signed requests and its order webhooks.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func contentDigest(body []byte) string {
	h := sha256.Sum256(body)
	return "sha-256=:" + base64.StdEncoding.EncodeToString(h[:]) + ":"
}

func coveredFor(h http.Header, hasBody bool) []string {
	c := []string{"@method", "@authority", "@path"}
	if hasBody {
		c = append(c, "content-digest", "content-type")
	}
	if h.Get("UCP-Agent") != "" {
		c = append(c, "ucp-agent")
	}
	if h.Get("Idempotency-Key") != "" {
		c = append(c, "idempotency-key")
	}
	return c
}

func sigBase(method, authority, path string, h http.Header, covered []string, params string) string {
	var b strings.Builder
	for _, c := range covered {
		var v string
		switch c {
		case "@method":
			v = method
		case "@authority":
			v = authority
		case "@path":
			v = path
		default:
			v = h.Get(c)
		}
		fmt.Fprintf(&b, "%q: %s\n", c, v)
	}
	fmt.Fprintf(&b, "\"@signature-params\": %s", params)
	return b.String()
}

func sigParams(covered []string, keyid string, created int64) string {
	q := make([]string, len(covered))
	for i, c := range covered {
		q[i] = strconv.Quote(c)
	}
	return fmt.Sprintf("(%s);created=%d;keyid=%q", strings.Join(q, " "), created, keyid)
}

// SignRequest sets Content-Digest (when a body is present), Signature-Input and Signature with ES256.
func SignRequest(r *http.Request, body []byte, key *ecdsa.PrivateKey, keyid string) error {
	if len(body) > 0 {
		r.Header.Set("Content-Digest", contentDigest(body))
	}
	covered := coveredFor(r.Header, len(body) > 0)
	params := sigParams(covered, keyid, time.Now().Unix())
	base := sigBase(r.Method, r.URL.Host, r.URL.Path, r.Header, covered, params)
	h := sha256.Sum256([]byte(base))
	rr, ss, err := ecdsa.Sign(rand.Reader, key, h[:])
	if err != nil {
		return err
	}
	sig := make([]byte, 64)
	rr.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	r.Header.Set("Signature-Input", "sig1="+params)
	r.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(sig)+":")
	return nil
}

// VerifyRequest checks the digest and the ES256 signature against the one public key (the benchmark's key lookup is
// a map read; a real verifier fetches the signer's profile once and caches it).
func VerifyRequest(r *http.Request, body []byte, pub *ecdsa.PublicKey) error {
	if len(body) > 0 && r.Header.Get("Content-Digest") != contentDigest(body) {
		return errors.New("digest_mismatch")
	}
	in := strings.TrimPrefix(r.Header.Get("Signature-Input"), "sig1=")
	sv := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Signature"), "sig1=:"), ":")
	if in == "" || sv == "" {
		return errors.New("signature_missing")
	}
	end := strings.Index(in, ")")
	if !strings.HasPrefix(in, "(") || end < 0 {
		return errors.New("signature_invalid")
	}
	var covered []string
	for _, f := range strings.Fields(in[1:end]) {
		u, err := strconv.Unquote(f)
		if err != nil {
			return errors.New("signature_invalid")
		}
		covered = append(covered, u)
	}
	base := sigBase(r.Method, r.Host, r.URL.Path, r.Header, covered, in)
	sig, err := base64.StdEncoding.DecodeString(sv)
	if err != nil || len(sig) != 64 {
		return errors.New("signature_invalid")
	}
	h := sha256.Sum256([]byte(base))
	if !ecdsa.Verify(pub, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return errors.New("signature_invalid")
	}
	return nil
}

func newES256() *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}
