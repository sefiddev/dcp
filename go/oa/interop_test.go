//go:build interop

package oa

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/open-action-protocol/go/oacrypto"
)

// The Go client against the TypeScript business (conformance/ts-server.ts), on the real wire.
func TestInteropWithTypeScript(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		name := map[bool]string{true: "hybrid", false: "classic business"}[hybrid]
		t.Run(name, func(t *testing.T) {
			agent, _ := oacrypto.NewIdentity(true)
			cmd := exec.Command("bun", "../../conformance/ts-server.ts")
			cmd.Env = append(os.Environ(), "OA_AGENT_ALG="+agent.Public().Alg, "OA_AGENT_PUB="+agent.Public().Encode(), "OA_HYBRID="+map[bool]string{true: "1", false: "0"}[hybrid])
			out, _ := cmd.StdoutPipe()
			cmd.Stderr = os.Stderr
			if err := cmd.Start(); err != nil {
				t.Skip("bun not found:", err)
			}
			defer cmd.Process.Kill()
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil || !strings.HasPrefix(line, "PORT ") {
				t.Fatalf("ts server: %q %v", line, err)
			}
			base := "http://127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(line, "PORT "))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			c := &Client{Identity: agent, AgentURL: "https://agent.example/.well-known/open-action.json", PQ: "preferred", Pins: &MemoryPins{}}
			site, err := c.Discover(ctx, base+WellKnown)
			if err != nil {
				t.Fatalf("discover: %v", err)
			}
			if site.Doc.HybridKeys() != hybrid {
				t.Fatalf("hybrid keys %v", site.Doc.HybridKeys())
			}
			r, err := c.Call(ctx, site, "products.search", map[string]string{"q": "Shahnameh"}, CallOptions{Plain: true})
			if err != nil || !strings.Contains(string(r.StructuredContent.Data), "Shahnameh") || r.StructuredContent.Cache.Mode != CacheTTL {
				t.Fatalf("plain: %+v %v", r, err)
			}
			r, err = c.Call(ctx, site, "cart.add", map[string]int{"quantity": 5}, CallOptions{Guest: "guest-1"})
			if err != nil || r.StructuredContent.Reason.Code != ReasonLimited || !strings.Contains(string(r.StructuredContent.Data), "guest-1") {
				t.Fatalf("sealed: %+v %v", r, err)
			}
			me := &Claims{Phone: "+989120000000", Via: "business"}
			r, err = c.Call(ctx, site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Identity: me})
			if err != nil || !strings.Contains(string(r.StructuredContent.Data), "+989120000000") {
				t.Fatalf("identity: %+v %v", r, err)
			}
			r, _ = c.Call(ctx, site, "orders.list", nil, CallOptions{})
			if r.StructuredContent.Reason.Code != ReasonSignin {
				t.Fatalf("needs signin: %+v", r.StructuredContent)
			}
			r, _ = c.Call(ctx, site, "orders.list", nil, CallOptions{Identity: me})
			if !r.IsError || r.Content[0].Text != "No orders yet." {
				t.Fatalf("refused: %+v", r)
			}
			r, _ = c.Call(ctx, site, "addresses.add", nil, CallOptions{Identity: me})
			if r.ResultType != "input_required" {
				t.Fatalf("input: %+v", r)
			}
			r, _ = c.Call(ctx, site, "addresses.add", nil, CallOptions{Identity: me, Inputs: map[string]json.RawMessage{"postcode": json.RawMessage(`"12345"`)}})
			if r.StructuredContent.Status != StatusDone {
				t.Fatalf("input answered: %+v", r)
			}
			r, _ = c.Call(ctx, site, "boom", nil, CallOptions{})
			if r.StructuredContent.Reason.Code != ReasonBusy {
				t.Fatalf("boom: %+v", r.StructuredContent)
			}
			rr, err := c.Read(ctx, site, "kb://shipping", "v4")
			if err != nil || !rr.NotModified {
				t.Fatalf("not modified: %+v %v", rr, err)
			}
			p, err := c.Changes(ctx, site, "", 1)
			if err != nil || len(p.Changes) != 1 || p.Changes[0].Version != "v4" || !p.More {
				t.Fatalf("changes: %+v %v", p, err)
			}
			tl, err := c.Tools(ctx, site)
			if err != nil || len(tl.Tools) != 5 || !tl.Tools[0].OAMeta().Public {
				t.Fatalf("tools: %+v %v", tl, err)
			}
		})
	}
}

// The Go client against the PHP business (conformance/php-server.php under PHP's built-in server), on the real wire.
func TestInteropWithPHP(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		t.Run(map[bool]string{true: "hybrid", false: "classic business"}[hybrid], func(t *testing.T) {
			agent, _ := oacrypto.NewIdentity(true)
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := l.Addr().String()
			l.Close()
			cmd := exec.Command("php", "-S", addr, "../../conformance/php-server.php")
			cmd.Env = append(os.Environ(), "OA_AGENT_ALG="+agent.Public().Alg, "OA_AGENT_PUB="+agent.Public().Encode(), "OA_HYBRID="+map[bool]string{true: "1", false: "0"}[hybrid], "OA_PHP_DIR="+t.TempDir())
			if err := cmd.Start(); err != nil {
				t.Skip("php not found:", err)
			}
			defer cmd.Process.Kill()
			base := "http://" + addr
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			c := &Client{Identity: agent, AgentURL: "https://agent.example/.well-known/open-action.json", PQ: "preferred", Pins: &MemoryPins{}}
			var site *Site
			for i := 0; i < 50; i++ {
				if site, err = c.Discover(ctx, base+WellKnown); err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err != nil {
				t.Fatalf("discover: %v", err)
			}
			if site.Doc.HybridKeys() != hybrid {
				t.Fatalf("hybrid keys %v", site.Doc.HybridKeys())
			}
			r, err := c.Call(ctx, site, "products.search", map[string]string{"q": "Shahnameh"}, CallOptions{Plain: true})
			if err != nil || !strings.Contains(string(r.StructuredContent.Data), "Shahnameh") {
				t.Fatalf("plain: %+v %v", r, err)
			}
			r, err = c.Call(ctx, site, "cart.add", map[string]int{"quantity": 5}, CallOptions{Guest: "guest-1"})
			if err != nil || r.StructuredContent.Reason.Code != ReasonLimited || !strings.Contains(string(r.StructuredContent.Data), "guest-1") {
				t.Fatalf("sealed: %+v %v", r, err)
			}
			me := &Claims{Phone: "+989120000000", Via: "business"}
			r, err = c.Call(ctx, site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Identity: me})
			if err != nil || !strings.Contains(string(r.StructuredContent.Data), "+989120000000") {
				t.Fatalf("identity: %+v %v", r, err)
			}
			if r, _ = c.Call(ctx, site, "orders.list", nil, CallOptions{}); r.StructuredContent.Reason.Code != ReasonSignin {
				t.Fatalf("needs signin: %+v", r.StructuredContent)
			}
			if r, _ = c.Call(ctx, site, "orders.list", nil, CallOptions{Identity: me}); !r.IsError || !strings.HasPrefix(r.Content[0].Text, "No orders yet.") {
				t.Fatalf("refused: %+v", r)
			}
			if r, _ = c.Call(ctx, site, "addresses.add", nil, CallOptions{Identity: me}); r.ResultType != "input_required" {
				t.Fatalf("input: %+v", r)
			}
			r, _ = c.Call(ctx, site, "addresses.add", nil, CallOptions{Identity: me, Inputs: map[string]json.RawMessage{"postcode": json.RawMessage(`{"action":"accept","content":{"postcode":"12345"}}`)}})
			if r.StructuredContent == nil || r.StructuredContent.Status != StatusDone {
				t.Fatalf("input answered: %+v", r)
			}
			if r, _ = c.Call(ctx, site, "boom", nil, CallOptions{}); r.StructuredContent.Reason.Code != ReasonBusy {
				t.Fatalf("boom: %+v", r.StructuredContent)
			}
			if tl, err := c.Tools(ctx, site); err != nil || len(tl.Tools) != 5 {
				t.Fatalf("tools: %+v %v", tl, err)
			}
		})
	}
}
