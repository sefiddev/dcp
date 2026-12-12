// DCP's lightness on a cheap WooCommerce host (Team Sefid docs/plans/2026-12-12-dcp-lightness.md; Soroush: «هدف ما
// سرعت نبود، هدف ما سبکی بود … یک جورایی شبیه سازی کنیم»).
//
//	dcp-bench light -base http://127.0.0.1:18600 -dir /opt/dcp-light -n 200
//
// The host is a real WordPress and WooCommerce on one vCPU (bench/light/compose.yml). DCP goes through the Sefid
// plugin's own endpoint; UCP, ACP and MCP through small WordPress doors over the same store callbacks
// (bench/light/dcp-light-doors.php). Every request carries X-Light-Id; the host's PHP writes each request's own CPU,
// wall time, peak memory and database queries (bench/light/light-prepend.php). This side counts the bytes both ways.
// Then the day is built from the unit costs (lightModel).
package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// lightConn counts the bytes of one connection into the driver's two counters.
type lightConn struct {
	net.Conn
	in, out *atomic.Int64
}

func (c lightConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.in.Add(int64(n))
	return n, err
}

func (c lightConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.out.Add(int64(n))
	return n, err
}

// lightRT puts the current label on every request.
type lightRT struct {
	base  http.RoundTripper
	label *atomic.Value
}

func (t lightRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if l, _ := t.label.Load().(string); l != "" {
		r.Header.Set("X-Light-Id", l)
	}
	return t.base.RoundTrip(r)
}

type lightDriver struct {
	base       string
	hc         *http.Client
	in, out    atomic.Int64
	label      atomic.Value
	bytes      map[string][]int64 // op → bytes both ways, per run
	reqs       map[string]int     // op → HTTP requests in one run (from the cost log)
	pickA, pkB string
}

func newLightDriver(base string) *lightDriver {
	d := &lightDriver{base: base, bytes: map[string][]int64{}, reqs: map[string]int{}}
	dial := &net.Dialer{Timeout: 10 * time.Second}
	tr := &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return lightConn{c, &d.in, &d.out}, nil
		}}
	d.hc = &http.Client{Transport: lightRT{tr, &d.label}, Timeout: 60 * time.Second}
	return d
}

// run does one op n times, each run its own label, and keeps the bytes of each run.
func (d *lightDriver) run(op string, n int, f func() error) {
	fails := 0
	for i := 0; i < n; i++ {
		d.label.Store(fmt.Sprintf("%s:%d", op, i))
		in0, out0 := d.in.Load(), d.out.Load()
		if err := f(); err != nil {
			fails++
			if fails <= 3 {
				log.Printf("%s run %d: %v", op, i, err)
			}
			continue
		}
		d.bytes[op] = append(d.bytes[op], d.in.Load()-in0+d.out.Load()-out0)
	}
	d.label.Store("")
	log.Printf("%s: %d runs, %d failed", op, n, fails)
}

func (d *lightDriver) do(method, path string, body any, hdr map[string]string, sign func(*http.Request, []byte) error) (map[string]any, error) {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	q, _ := http.NewRequest(method, d.base+path, bytes.NewReader(b))
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		q.Header.Set(k, v)
	}
	if sign != nil {
		if err := sign(q, b); err != nil {
			return nil, err
		}
	}
	resp, err := d.hc.Do(q)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, firstN(raw, 200))
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func firstN(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	return string(b)
}

func light(args []string) {
	fs := flag.NewFlagSet("light", flag.ExitOnError)
	base := fs.String("base", "http://127.0.0.1:18600", "the WordPress host")
	dir := fs.String("dir", "/opt/dcp-light", "the host's folder (html/agent.json, costs/)")
	n := fs.Int("n", 200, "runs per request type")
	cold := fs.Int("cold", 60, "runs of a first contact (a new agent each time)")
	out := fs.String("out", "results", "where the results go")
	guard := fs.String("guard", "options", "where the plugin keeps nonces: options (3.7) or table (3.8)")
	_ = fs.Parse(args)
	lightGuardTable = *guard == "table" || *guard == "stateless"
	lightStateless = *guard == "stateless"
	ctx := context.Background()
	d := newLightDriver(*base)

	// the agent's signed document where the host's PHP fetches it (http://web/agent.json, allowed by the doors plugin)
	agentID, _ := oacrypto.IdentityFromSeed(seed("light-agent-sign", 64))
	agentURL := "http://web/agent.json"
	agentSrv := &oa.Server{Doc: oa.Document{Name: "Light bench agent", PQ: "required"}, Identity: agentID, SignKID: "light-1"}
	rec := httptest.NewRecorder()
	agentSrv.ServeDiscovery(rec, httptest.NewRequest("GET", "/", nil))
	must(os.WriteFile(filepath.Join(*dir, "html", "agent.json"), rec.Body.Bytes(), 0o644))
	// UCP's signer, its public half where the host's PHP reads it
	ucpKey := es256("light-ucp-agent")
	der, _ := x509.MarshalPKIXPublicKey(&ucpKey.PublicKey)
	must(os.WriteFile(filepath.Join(*dir, "costs", "ucp-agent.pem"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0o644))
	logPath := filepath.Join(*dir, "costs", "cost.log")
	_ = os.Truncate(logPath, 0)

	// two products to buy, from a plain search
	res, err := d.do("POST", "/wp-json/light/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "search_products", "arguments": map[string]any{"query": "light"}}}, nil, nil)
	if err != nil {
		log.Fatal(err)
	}
	ps := res["result"].(map[string]any)["structuredContent"].(map[string]any)["products"].([]any)
	d.pickA, d.pkB = ps[0].(map[string]any)["id"].(string), ps[1].(map[string]any)["id"].(string)
	// warm the host: opcache, WooCommerce's caches
	for i := 0; i < 20; i++ {
		_, _ = d.do("POST", "/wp-json/light/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "search_products", "arguments": map[string]any{"query": "light"}}}, nil, nil)
	}

	docURL := *base + oa.WellKnown
	newClient := func() *oa.Client {
		return &oa.Client{Identity: agentID, AgentURL: agentURL, PQ: "required", Pins: &oa.MemoryPins{}, HTTP: d.hc}
	}
	done := func(r *oa.CallResult, err error) error {
		if err != nil {
			return err
		}
		if r.StructuredContent == nil || r.StructuredContent.Status != oa.StatusDone {
			return fmt.Errorf("not done: %+v", r.StructuredContent)
		}
		return nil
	}
	who := &oa.Claims{Sub: "2", Via: "business"}
	search := map[string]any{"q": "light", "limit": 10}

	// ── DCP, through the plugin ──
	d.run("dcp.first", *cold, func() error { // a new agent: the document, the hybrid handshake with the first call inside
		c := newClient()
		s, err := c.Discover(ctx, docURL)
		if err != nil {
			return err
		}
		return done(c.Call(ctx, s, "products.get", map[string]any{"id": d.pickA}, oa.CallOptions{Read: true}))
	})
	disc, etag := d.discoveryETag()
	_ = disc
	d.run("dcp.doc304", *n, func() error { // the hourly refresh of a document the agent has
		q, _ := http.NewRequest("GET", *base+"/wp-json/sefid/v1/open-action/discovery", nil)
		q.Header.Set("If-None-Match", etag)
		r, err := d.hc.Do(q)
		if err != nil {
			return err
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		if r.StatusCode != 304 {
			return fmt.Errorf("doc: %d", r.StatusCode)
		}
		return nil
	})
	c := newClient()
	s, err := c.Discover(ctx, docURL)
	if err != nil {
		log.Fatal(err)
	}
	if err := done(c.Call(ctx, s, "products.get", map[string]any{"id": d.pickA}, oa.CallOptions{})); err != nil {
		log.Fatal("dcp session: ", err)
	}
	d.run("dcp.search", *n, func() error { return done(c.Call(ctx, s, "products.search", search, oa.CallOptions{})) })
	d.run("dcp.search.plain", *n, func() error {
		return done(c.Call(ctx, s, "products.search", search, oa.CallOptions{Plain: true}))
	})
	d.run("dcp.get", *n, func() error {
		return done(c.Call(ctx, s, "products.get", map[string]any{"id": d.pickA}, oa.CallOptions{}))
	})
	d.run("dcp.status", *n, func() error {
		return done(c.Call(ctx, s, "orders.mine", map[string]any{"limit": 1}, oa.CallOptions{Identity: who}))
	})
	d.run("dcp.journey", *n, func() error { // the cart emptied, two lines, the order: one pipeline
		steps, err := c.Pipeline(ctx, s, []oa.Step{
			{ID: "clear", Name: "cart.clear", Arguments: mustJSON(map[string]any{})},
			{ID: "a", Name: "cart.add", Arguments: mustJSON(map[string]any{"productId": d.pickA, "quantity": 1})},
			{ID: "b", Name: "cart.add", Arguments: mustJSON(map[string]any{"productId": d.pkB, "quantity": 2})},
			{ID: "order", Name: "checkout.start", Arguments: mustJSON(map[string]any{"addressId": "shipping", "sefidConversation": "bench"})},
		}, oa.CallOptions{Identity: who, IdempotencyKey: oa.NewKey()})
		if err != nil {
			return err
		}
		if len(steps) != 4 || steps[3].Result == nil || steps[3].Result.StructuredContent == nil || steps[3].Result.StructuredContent.Status != oa.StatusDone {
			return fmt.Errorf("pipeline: %d steps", len(steps))
		}
		return nil
	})

	// ── UCP REST, plain and signed (RFC 9421, ES256) ──
	ucpH := func() map[string]string {
		return map[string]string{"UCP-Agent": `profile="https://agent.example/.well-known/ucp"`, "Request-Id": rid()}
	}
	for _, signed := range []bool{false, true} {
		name := "ucp"
		var sign func(*http.Request, []byte) error
		if signed {
			name = "ucp.signed"
			sign = func(q *http.Request, b []byte) error { return SignRequest(q, b, ucpKey, "light-ucp-1") }
		}
		if !signed {
			d.run("ucp.first", *cold, func() error {
				if _, err := d.do("GET", "/wp-json/light/ucp/profile", nil, nil, nil); err != nil {
					return err
				}
				_, err := d.do("POST", "/wp-json/light/ucp/catalog/lookup", map[string]any{"ids": []string{d.pickA}}, ucpH(), sign)
				return err
			})
			d.run("ucp.profile", *n, func() error { _, err := d.do("GET", "/wp-json/light/ucp/profile", nil, nil, nil); return err })
		}
		d.run(name+".search", *n, func() error {
			_, err := d.do("POST", "/wp-json/light/ucp/catalog/search", map[string]any{"query": "light"}, ucpH(), sign)
			return err
		})
		d.run(name+".get", *n, func() error {
			_, err := d.do("POST", "/wp-json/light/ucp/catalog/lookup", map[string]any{"ids": []string{d.pickA}}, ucpH(), sign)
			return err
		})
		d.run(name+".status", *n, func() error {
			_, err := d.do("GET", "/wp-json/light/ucp/orders/latest", nil, ucpH(), sign)
			return err
		})
		d.run(name+".journey", *n, func() error { // create with the lines and the buyer, then the address
			h := ucpH()
			h["Idempotency-Key"] = oa.NewKey()
			co, err := d.do("POST", "/wp-json/light/ucp/checkout-sessions", map[string]any{
				"line_items": []any{map[string]any{"item": map[string]any{"id": d.pickA}, "quantity": 1}, map[string]any{"item": map[string]any{"id": d.pkB}, "quantity": 2}},
				"buyer":      map[string]any{"email": "buyer@example.com", "first_name": "Sam"}}, h, sign)
			if err != nil {
				return err
			}
			id, _ := co["id"].(string)
			h = ucpH()
			h["Idempotency-Key"] = oa.NewKey()
			_, err = d.do("PUT", "/wp-json/light/ucp/checkout-sessions/"+id, map[string]any{"fulfillment": map[string]any{"methods": []any{map[string]any{"type": "shipping",
				"destinations": []any{map[string]any{"street_address": "1 Light Street", "address_locality": "Tehran", "postal_code": "1234567890", "address_country": "IR"}}}}}}, h, sign)
			return err
		})
	}

	// ── ACP, plain and signed ──
	for _, signed := range []bool{false, true} {
		name := "acp"
		if signed {
			name = "acp.signed"
		}
		d.run(name+".journey", *n, func() error {
			body := map[string]any{"line_items": []any{map[string]any{"id": d.pickA, "quantity": 1}, map[string]any{"id": d.pkB, "quantity": 2}},
				"buyer":               map[string]any{"email": "buyer@example.com", "first_name": "Sam", "last_name": "Bench"},
				"fulfillment_details": map[string]any{"name": "Sam Bench", "address": map[string]any{"line_one": "1 Light Street", "city": "Tehran", "country": "IR", "postal_code": "1234567890"}}}
			h := map[string]string{"Authorization": "Bearer bench-acp-token", "API-Version": "2026-04-17", "Idempotency-Key": oa.NewKey(), "Request-Id": rid()}
			var sign func(*http.Request, []byte) error
			if signed {
				sign = func(q *http.Request, b []byte) error {
					ts := time.Now().UTC().Format(time.RFC3339)
					q.Header.Set("Timestamp", ts)
					q.Header.Set("Signature", acpSign([]byte("bench-acp-hmac-key"), b, ts))
					return nil
				}
			}
			_, err := d.do("POST", "/wp-json/light/acp/checkout_sessions", body, h, sign)
			return err
		})
	}

	// ── plain MCP ──
	rpc := func(method string, params any) error {
		r, err := d.do("POST", "/wp-json/light/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, map[string]string{"Accept": "application/json, text/event-stream"}, nil)
		if err != nil {
			return err
		}
		if _, bad := r["error"]; bad {
			return fmt.Errorf("mcp: %v", r["error"])
		}
		return nil
	}
	d.run("mcp.first", *cold, func() error { // a new session: initialize, the tools, the first call
		if err := rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "bench", "version": "1"}}); err != nil {
			return err
		}
		if err := rpc("tools/list", map[string]any{}); err != nil {
			return err
		}
		return rpc("tools/call", map[string]any{"name": "get_product", "arguments": map[string]any{"id": d.pickA}})
	})
	d.run("mcp.search", *n, func() error {
		return rpc("tools/call", map[string]any{"name": "search_products", "arguments": map[string]any{"query": "light"}})
	})
	d.run("mcp.get", *n, func() error {
		return rpc("tools/call", map[string]any{"name": "get_product", "arguments": map[string]any{"id": d.pickA}})
	})
	d.run("mcp.status", *n, func() error {
		return rpc("tools/call", map[string]any{"name": "get_order", "arguments": map[string]any{}})
	})
	d.run("mcp.journey", *n, func() error {
		return rpc("tools/call", map[string]any{"name": "create_checkout", "arguments": map[string]any{"items": []any{map[string]any{"productId": d.pickA, "quantity": 1}, map[string]any{"productId": d.pkB, "quantity": 2}},
			"email": "buyer@example.com", "address": "1 Light Street", "city": "Tehran"}})
	})

	time.Sleep(500 * time.Millisecond)
	costs := readCosts(logPath)
	stamp := time.Now().UTC().Format("20060102-1504")
	must(os.MkdirAll(*out, 0o755))
	raw, _ := json.MarshalIndent(map[string]any{"bytes": d.bytes, "costs": costs}, "", " ")
	must(os.WriteFile(filepath.Join(*out, "light-raw-"+stamp+".json"), raw, 0o644))
	md := lightReport(d, costs)
	must(os.WriteFile(filepath.Join(*out, "light-"+stamp+".md"), []byte(md), 0o644))
	fmt.Println(md)
}

func (d *lightDriver) discoveryETag() ([]byte, string) {
	r, err := d.hc.Get(d.base + "/wp-json/sefid/v1/open-action/discovery")
	if err != nil {
		log.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return b, r.Header.Get("ETag")
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// lightCost is one op's run: its requests summed.
type lightCost struct {
	CPU, Wall, Mem, Queries int64
	Requests                int
}

// readCosts reads the host's log: «op:i cpu_us wall_us mem queries status», summed per run.
func readCosts(path string) map[string][]lightCost {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	runs := map[string]*lightCost{}
	var order []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		key := f[0]
		c, ok := runs[key]
		if !ok {
			c = &lightCost{}
			runs[key] = c
			order = append(order, key)
		}
		cpu, _ := strconv.ParseInt(f[1], 10, 64)
		wall, _ := strconv.ParseInt(f[2], 10, 64)
		mem, _ := strconv.ParseInt(f[3], 10, 64)
		q, _ := strconv.ParseInt(f[4], 10, 64)
		c.CPU += cpu
		c.Wall += wall
		c.Queries += q
		if mem > c.Mem {
			c.Mem = mem
		}
		c.Requests++
	}
	out := map[string][]lightCost{}
	for _, key := range order {
		op, _, _ := strings.Cut(key, ":")
		out[op] = append(out[op], *runs[key])
	}
	return out
}

func median64(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

type lightUnit struct {
	CPUus, Bytes, Mem, Queries int64
	Requests                   int
	Runs                       int
}

func unitOf(d *lightDriver, costs map[string][]lightCost, op string) lightUnit {
	var cpu, mem, q []int64
	reqs := 0
	for _, c := range costs[op] {
		cpu = append(cpu, c.CPU)
		mem = append(mem, c.Mem)
		q = append(q, c.Queries)
		if c.Requests > reqs {
			reqs = c.Requests
		}
	}
	return lightUnit{CPUus: median64(cpu), Bytes: median64(d.bytes[op]), Mem: median64(mem), Queries: median64(q), Requests: reqs, Runs: len(costs[op])}
}

// lightAgain prints the report again from a run's raw file (the model can change without another run).
func lightAgain(args []string) {
	if len(args) < 1 {
		log.Fatal("light-report <light-raw-*.json> [table]")
	}
	lightGuardTable = len(args) > 1 && (args[1] == "table" || args[1] == "stateless")
	lightStateless = len(args) > 1 && args[1] == "stateless"
	b, err := os.ReadFile(args[0])
	must(err)
	var raw struct {
		Bytes map[string][]int64     `json:"bytes"`
		Costs map[string][]lightCost `json:"costs"`
	}
	must(json.Unmarshal(b, &raw))
	fmt.Println(lightReport(&lightDriver{bytes: raw.Bytes}, raw.Costs))
}
