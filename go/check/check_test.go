package check

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// A shop that breaks one rule must fail that check and no level above it may be called reached: a checker that only
// says yes is worth nothing.
func TestBrokenShops(t *testing.T) {
	const agentURL = "https://agent.example/.well-known/open-action.json"
	agent, _ := oacrypto.NewIdentity(false)
	good := func() *oa.Server {
		id, _ := oacrypto.NewIdentity(false)
		done := func(typ, data string) func(context.Context, *oa.Call) (*oa.CallResult, error) {
			return func(context.Context, *oa.Call) (*oa.CallResult, error) {
				return oa.Answer(oa.Done(typ, json.RawMessage(data))), nil
			}
		}
		pub := oa.ToolMeta{Public: true, Read: true}
		return &oa.Server{Doc: oa.Document{Name: "Shop", Profiles: []string{oa.CommerceProfile}}, Identity: id, SignKID: "s", Replay: &oacrypto.MemoryGuard{},
			Agents: oa.StaticAgents{agentURL: {Sign: agent.Public(), PQ: "preferred"}}, Feed: &oa.MemoryFeed{},
			Tools: []oa.Tool{
				{Def: oa.ToolDef{Name: "products.search"}, Meta: pub, Handle: done("product-list@1", `{"products":[{"id":"1","title":"Kettle","price":{"amount":3400,"currency":"EUR"},"inStock":true}]}`)},
				{Def: oa.ToolDef{Name: "products.get"}, Meta: pub, Handle: done("product@1", `{}`)},
				{Def: oa.ToolDef{Name: "cart.add"}, Handle: done("cart@1", `{"rev":1}`)},
				{Def: oa.ToolDef{Name: "checkout.start"}, Meta: oa.ToolMeta{Signin: "yes", Confirm: "yes", Key: "required"}, Handle: done("order@1", `{"id":"1"}`)},
			}}
	}
	run := func(t *testing.T, s *oa.Server, wrap func(http.Handler) http.Handler) *Report {
		mux := http.NewServeMux()
		var h http.Handler = mux
		if wrap != nil {
			h = wrap(mux)
		}
		ts := httptest.NewServer(h)
		t.Cleanup(ts.Close)
		s.Doc.Endpoint, s.Host = ts.URL+"/dcp", strings.TrimPrefix(ts.URL, "http://")
		mux.Handle("/dcp", s)
		mux.HandleFunc(oa.WellKnown, s.ServeDiscovery)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r, err := Run(ctx, ts.URL+oa.WellKnown, Options{Agent: agent, AgentURL: agentURL})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := run(t, good(), nil); !r.OK() || r.Level(Sells) != "reached" || r.Level(Speaks) != "reached" {
		t.Fatalf("the good shop:\n%s", r.Text())
	}
	for _, c := range []struct {
		name, level, fails string
		breakIt            func(*oa.Server)
		wrap               func(http.Handler) http.Handler
	}{
		{"prices as text", Reads, "products in the shared shape", func(s *oa.Server) {
			s.Tools[0].Handle = func(context.Context, *oa.Call) (*oa.CallResult, error) {
				return oa.Answer(oa.Done("product-list@1", json.RawMessage(`{"products":[{"id":"1","title":"Kettle","price":34.5}]}`))), nil
			}
		}, nil},
		{"no memory of writes", Sells, "a write captured and sent again is refused", func(s *oa.Server) { s.Replay = nil }, nil},
		{"an order with no key", Sells, "orders and addresses say they need a once-only key", func(s *oa.Server) { s.Tools[3].Meta.Key = "" }, nil},
		{"an order with no yes", Sells, "an order asks for the person's yes", func(s *oa.Server) { s.Tools[3].Meta.Confirm = "none" }, nil},
		{"its own shapes only", Sells, "the document names the public commerce profile", func(s *oa.Server) { s.Doc.Profiles = nil }, nil},
		{"a changed document", Reads, "the document is signed by its own first key", nil, func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != oa.WellKnown {
					h.ServeHTTP(w, r)
					return
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				_, _ = io.WriteString(w, strings.Replace(rec.Body.String(), `"Shop"`, `"Shoq"`, 1))
			})
		}},
		{"signatures never looked at", Sells, "a changed body is refused", nil, func(h http.Handler) http.Handler {
			// a shop that believes the name in the header: any signed request is taken as the agent's and signed afresh
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Signature-Input") != "" {
					_, _ = io.Copy(io.Discard, r.Body)
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"resultType":"complete","tools":[],"structuredContent":{"oa":"1","status":"done"}}}`)
					return
				}
				h.ServeHTTP(w, r)
			})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := good()
			if c.breakIt != nil {
				c.breakIt(s)
			}
			r := run(t, s, c.wrap)
			found := false
			for _, x := range r.Results {
				found = found || (x.Name == c.fails && x.Status == Fail)
			}
			if !found || r.Level(c.level) != "not reached" || r.OK() {
				t.Fatalf("%q did not fail:\n%s", c.fails, r.Text())
			}
		})
	}
}

func TestNothingToCheck(t *testing.T) {
	for _, u := range []string{"http://books.example/", "ftp://x.example", "", "http://127.0.0.1:1/x"} {
		if _, err := Run(context.Background(), u, Options{}); err == nil {
			t.Errorf("%q was checked", u)
		}
	}
	if got := oneLine("a\x1b[31mred\u202e\nb", 80); got != "a[31mredb" {
		t.Errorf("a stranger's text reaches the terminal as %q", got)
	}
}
