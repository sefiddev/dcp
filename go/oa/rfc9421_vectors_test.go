package oa

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sefiddev/dcp/go/oacrypto"
)

// The shared RFC 9421 vectors, read at the time each case says: the signature library keeps its own clock, so each case
// runs in a bubble whose clock is moved there.
func TestRFC9421Vectors(t *testing.T) {
	raw, err := os.ReadFile("../../conformance/rfc9421-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		RFC struct {
			Key  string `json:"public_key"`
			Base string `json:"base"`
			Sig  []byte `json:"signature"`
		} `json:"rfc9421_b26"`
		Agent struct {
			URL string       `json:"url"`
			JWK oacrypto.JWK `json:"jwk"`
		} `json:"agent"`
		Cases []struct {
			Name    string
			OK      bool
			Now     int64
			Request struct {
				Method, Authority, Path, Body string
				Headers                       map[string]string
			}
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	k, _ := base64.RawURLEncoding.DecodeString(v.RFC.Key)
	if !ed25519.Verify(k, []byte(v.RFC.Base), v.RFC.Sig) {
		t.Fatal("RFC 9421 B.2.6")
	}
	key, err := oacrypto.ParsePublicIdentity(oacrypto.SignClassic, v.Agent.JWK.X)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(_ context.Context, signer, _ string) (oacrypto.PublicIdentity, error) {
		if signer != v.Agent.URL {
			return oacrypto.PublicIdentity{}, errors.New("unknown agent")
		}
		return key, nil
	}
	if len(v.Cases) < 12 {
		t.Fatalf("only %d cases", len(v.Cases))
	}
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(time.Unix(c.Now, 0)))
				r, err := http.NewRequest(c.Request.Method, "https://"+c.Request.Authority+c.Request.Path, bytes.NewReader([]byte(c.Request.Body)))
				if err != nil {
					t.Fatal(err)
				}
				for k, x := range c.Request.Headers {
					r.Header.Set(k, x)
				}
				_, _, err = VerifyRequest(t.Context(), r, []byte(c.Request.Body), "", lookup, time.Now())
				if (err == nil) != c.OK {
					t.Fatalf("ok %v, got %v", c.OK, err)
				}
			})
		})
	}
}
