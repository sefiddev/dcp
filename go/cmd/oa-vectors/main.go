// Command oa-vectors writes the shared conformance vectors (../conformance/vectors.json) from fixed seeds.
package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

func seed(n int, b byte) []byte {
	s := make([]byte, n)
	for i := range s {
		s[i] = b + byte(i)
	}
	return s
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type identityVec struct {
	Seed    string `json:"seed"`
	Alg     string `json:"alg"`
	Pub     string `json:"pub"`
	Purpose string `json:"purpose"`
	Payload string `json:"payload"`
	Sig     string `json:"sig"`
}

func main() {
	out := map[string]any{"note": "Open Action v1 conformance vectors, made by the Go SDK from fixed seeds"}
	var ids []identityVec
	for _, hybrid := range []bool{true, false} {
		n := 32
		if hybrid {
			n = 64
		}
		id := must(oacrypto.IdentityFromSeed(seed(n, 1)))
		payload := `{"a":1,"€":"x"}`
		ids = append(ids, identityVec{Seed: hex.EncodeToString(id.Seed()), Alg: id.Public().Alg, Pub: id.Public().Encode(), Purpose: oacrypto.PurposeDiscovery, Payload: payload, Sig: must(id.Sign(oacrypto.PurposeDiscovery, []byte(payload)))})
	}
	out["identities"] = ids

	var sessions []map[string]any
	for _, hybrid := range []bool{true, false} {
		kn, in := 32, 32
		if hybrid {
			kn, in = 96, 64
		}
		biz := must(oacrypto.IdentityFromSeed(seed(in, 40)))
		kem := must(oacrypto.KEMKeyFromSeed(seed(kn, 90)))
		agent := must(oacrypto.IdentityFromSeed(seed(in, 7)))
		now := time.Unix(1_800_000_000, 0)
		p := must(oacrypto.OpenSession(agent, "https://agent.example/.well-known/open-action.json", "k1", kem.Public(), hybrid, now))
		bs, ans, err := oacrypto.AcceptSession(biz, kem, p.Request(), agent.Public(), hybrid, now)
		if err != nil {
			panic(err)
		}
		as := must(p.Finish(ans, biz.Public(), now))
		msg := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"cart.get"}}`
		m := must(as.Seal("POST", "/api/v1/open-action", []byte(msg), now))
		back := must(bs.Seal("POST", "/api/v1/open-action", []byte(`{"ok":true}`), now))
		sessions = append(sessions, map[string]any{
			"hybrid": hybrid, "kemSeed": hex.EncodeToString(kem.Seed()), "kemPub": kem.Public().Encode(), "kemAlg": kem.Public().Alg,
			"businessSeed": hex.EncodeToString(biz.Seed()), "agentSeed": hex.EncodeToString(agent.Seed()), "agentPub": agent.Public().Encode(), "agentAlg": agent.Public().Alg,
			"time": now.Unix(), "request": p.Request(), "sid": ans.SID,
			"sealed":     map[string]any{"method": "POST", "path": "/api/v1/open-action", "nonce": m.Nonce, "time": m.Time, "body": hex.EncodeToString(m.Body), "plain": msg},
			"answer":     map[string]any{"nonce": back.Nonce, "time": back.Time, "body": hex.EncodeToString(back.Body), "plain": `{"ok":true}`},
			"agentStore": as.Store(),
		})
	}
	out["sessions"] = sessions
	canon := map[string]string{}
	for _, in := range []string{`{"b":2,"a":1}`, `{"a":[3,{"z":1,"y":null}],"€":true}`, `1.0`, `1e21`, `0.000001`, `1e-7`, `-0`, `"é\n\u001f"`, `{"�":1,"𐀀":2}`, `[0.1,100,1e300,-5e-324]`} {
		canon[in] = string(must(oacrypto.Canonical([]byte(in))))
	}
	out["canonical"] = canon
	// the discovery document's ETag (decision 0251): every SDK gives the same tag for the same bytes
	etags := map[string]string{}
	for _, in := range []string{`{"openAction":"1","name":"سفید"}`, ``, `{"a":1}`} {
		etags[in] = oa.DocETag([]byte(in))
	}
	out["etag"] = etags
	b := must(json.MarshalIndent(out, "", "  "))
	if err := os.WriteFile("../conformance/vectors.json", append(b, '\n'), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote ../conformance/vectors.json")
}
