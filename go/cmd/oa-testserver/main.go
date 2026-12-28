// Command oa-testserver is an Open Action business made with the Go SDK, for the other SDKs' client tests: it trusts
// the agent whose discovery URL, alg and key come in OA_AGENT_URL, OA_AGENT_ALG and OA_AGENT_PUB, prints «PORT n»
// and serves until killed. Its tools echo what they got, so a test sees the arguments and the identity arrive.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

func main() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	base := "http://" + l.Addr().String()
	id, _ := oacrypto.NewIdentity(os.Getenv("OA_HYBRID") != "0")
	kem, _ := oacrypto.NewKEMKey(os.Getenv("OA_HYBRID") != "0")
	agentKey, err := oacrypto.ParsePublicIdentity(os.Getenv("OA_AGENT_ALG"), os.Getenv("OA_AGENT_PUB"))
	if err != nil {
		panic(err)
	}
	echo := func(_ context.Context, c *oa.Call) (*oa.CallResult, error) {
		var args any
		_ = json.Unmarshal(c.Args, &args)
		return oa.Answer(oa.Done("", map[string]any{"tool": c.Name, "args": args, "agent": c.Agent})), nil
	}
	srv := &oa.Server{
		Doc: oa.Document{Name: "Go business", Endpoint: base + "/oa"}, Host: l.Addr().String(), Identity: id,
		KEMs: map[string]*oacrypto.KEMKey{"k1": kem}, SignKID: "s1",
		Agents:   oa.StaticAgents{os.Getenv("OA_AGENT_URL"): {Sign: agentKey, PQ: "preferred", Hybrid: agentKey.Hybrid()}},
		Sessions: &oa.MemorySessions{}, Replay: &oacrypto.MemoryGuard{},
		Tools: []oa.Tool{
			{Def: oa.ToolDef{Name: "payment.result"}, Handle: echo},
			{Def: oa.ToolDef{Name: "notify"}, Handle: echo},
			{Def: oa.ToolDef{Name: "products.search"}, Meta: oa.ToolMeta{Public: true}, Handle: echo},
			// asks for a postcode the first time, and says the answer back on the second call (the SDKs' elicitation)
			{Def: oa.ToolDef{Name: "ask.postcode"}, Handle: func(ctx context.Context, c *oa.Call) (*oa.CallResult, error) {
				if _, has := c.Inputs["postcode"]; !has {
					return oa.NeedInput("postcode", "Postcode?", map[string]any{"type": "object", "properties": map[string]any{"postcode": map[string]string{"type": "string"}}}), nil
				}
				return oa.Answer(oa.Done("answer@1", map[string]any{"postcode": c.Inputs["postcode"]})), nil
			}},
		},
	}
	mux := http.NewServeMux()
	mux.Handle("/oa", srv)
	mux.HandleFunc(oa.WellKnown, srv.ServeDiscovery)
	fmt.Println("PORT", l.Addr().(*net.TCPAddr).Port)
	_ = http.Serve(l, mux)
}
