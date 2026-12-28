// Package check looks at a DCP business from the outside and says which level of the spec it reaches (§11.2). It needs
// no account anywhere: it reads what any stranger may read and, with the key of an agent the business accepts, tries
// the signed road too. It never places an order: the writes it sends name a product that does not exist, and it asks
// for checkout only without the key that checkout must refuse to run without.
package check

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sefiddev/dcp/go/internal/handsig"
	"github.com/sefiddev/dcp/go/news"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// The levels, lowest first (spec §11.2).
const (
	Reads  = "reads"
	Sells  = "sells"
	Speaks = "speaks first"
)

// Levels in their order.
var Levels = []string{Reads, Sells, Speaks}

// What one check came to.
const (
	Pass = "pass"
	Fail = "FAIL"
	Skip = "not tested" // the business may well do it; this run could not see it, and says why
	Note = "note"       // worth knowing, counts for nothing
)

// Result is one check.
type Result struct {
	Level  string `json:"level"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Spec   string `json:"spec"`
}

// LevelResult is what a level came to: "reached", "not reached", "not claimed" or "not proven" (nothing failed, and
// something this level needs could not be tested).
type LevelResult struct {
	Level  string `json:"level"`
	Result string `json:"result"`
}

// Report is the whole run.
type Report struct {
	URL     string        `json:"url"`
	Name    string        `json:"name,omitempty"`
	At      string        `json:"at"`
	Agent   string        `json:"agent,omitempty"` // the agent it signed as, "" for a stranger
	Levels  []LevelResult `json:"levels"`
	Passed  int           `json:"passed"`
	Failed  int           `json:"failed"`
	Skipped int           `json:"notTested"`
	Results []Result      `json:"results"`
}

// OK says whether nothing failed.
func (r *Report) OK() bool { return r.Failed == 0 }

// Level is the result of one level.
func (r *Report) Level(name string) string {
	for _, l := range r.Levels {
		if l.Level == name {
			return l.Result
		}
	}
	return ""
}

// Options of a run.
type Options struct {
	// Agent and AgentURL are an agent this business accepts; without them the signed road is tried as a stranger only
	Agent    *oacrypto.Identity
	AgentURL string
	// Query is what to search the products for; default "a"
	Query string
	// HTTP is the client; default oa.SafeHTTPClient, which reaches public addresses and, by its literal name, this machine
	HTTP *http.Client
}

type run struct {
	Options
	ctx    context.Context
	rep    *Report
	site   *oa.Site
	key    oacrypto.PublicIdentity
	client *oa.Client
	tools  map[string]oa.ToolDef
	claims map[string]bool
	push   []string
	events bool
	feed   bool // oa/changes declared
}

func (r *run) add(level, spec, name, status, detail string) {
	r.rep.Results = append(r.rep.Results, Result{Level: level, Name: name, Status: status, Detail: oneLine(detail, 300), Spec: spec})
}

func (r *run) check(level, spec, name string, err error, detail string) bool {
	if err != nil {
		r.add(level, spec, name, Fail, err.Error())
		return false
	}
	r.add(level, spec, name, Pass, detail)
	return true
}

// Run checks the business whose document is at docURL (a bare host's document is at oa.WellKnown). An error means there
// was nothing to check: a bad address, or nobody answering.
func Run(ctx context.Context, docURL string, o Options) (*Report, error) {
	if o.HTTP == nil {
		o.HTTP = oa.SafeHTTPClient(20 * time.Second)
	}
	if o.Query == "" {
		o.Query = "a"
	}
	if (o.Agent == nil) != (o.AgentURL == "") {
		return nil, errors.New("an agent needs both its key and its document's address")
	}
	if err := oa.CheckFetchURL(docURL); err != nil {
		return nil, errors.New("the address must be https (plain http only for this machine)")
	}
	r := &run{Options: o, ctx: ctx, claims: map[string]bool{Reads: true}, rep: &Report{URL: docURL, At: time.Now().UTC().Format(time.RFC3339), Agent: o.AgentURL}}
	resp, body, err := r.get(docURL, nil)
	if err != nil {
		return nil, fmt.Errorf("no answer: %w", err)
	}
	if r.discovery(docURL, resp, body) && r.listing() {
		r.reading()
		r.refusals()
		r.selling()
		r.speaking()
	}
	r.finish()
	return r.rep, nil
}

func (r *run) finish() {
	for _, x := range r.rep.Results {
		switch x.Status {
		case Pass:
			r.rep.Passed++
		case Fail:
			r.rep.Failed++
		case Skip:
			r.rep.Skipped++
		}
	}
	below := true // a level is reached only when the ones under it are
	for _, l := range Levels {
		res := "reached"
		any := false
		for _, x := range r.rep.Results {
			if x.Level != l {
				continue
			}
			any = any || x.Status == Pass
			if x.Status == Fail {
				res = "not reached"
			} else if x.Status == Skip && res == "reached" {
				res = "not proven"
			}
		}
		switch {
		case !r.claims[l]:
			res = "not claimed"
		case !any || !below:
			res = "not reached"
		}
		if l == Reads {
			below = res == "reached"
		}
		r.rep.Levels = append(r.rep.Levels, LevelResult{l, res})
	}
}

// ───────────────────────── the wire ─────────────────────────

func (r *run) do(req *http.Request) (*http.Response, []byte, error) {
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp, b, err
}

func (r *run) get(u string, h map[string]string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	return r.do(req)
}

type answer struct {
	http int
	rpc  oa.Response
	call oa.CallResult
	json bool
}

func (a answer) code() int {
	if a.rpc.Error != nil {
		return a.rpc.Error.Code
	}
	return 0
}

// refused says the business did not do it: an HTTP refusal, a JSON-RPC error, or its own «no» in the envelope.
func (a answer) refused() bool {
	return a.http >= 400 || a.rpc.Error != nil || (a.call.StructuredContent != nil && a.call.StructuredContent.Status != oa.StatusDone)
}

func (a answer) String() string {
	switch {
	case a.rpc.Error != nil:
		return fmt.Sprintf("HTTP %d, error %d", a.http, a.rpc.Error.Code)
	case a.call.StructuredContent != nil:
		s := a.call.StructuredContent.Status
		if a.call.StructuredContent.Reason != nil {
			s += " (" + clean(a.call.StructuredContent.Reason.Code) + ")"
		}
		return fmt.Sprintf("HTTP %d, %s", a.http, s)
	}
	return fmt.Sprintf("HTTP %d", a.http)
}

func (r *run) post(body string, h map[string]string) (answer, error) {
	req, err := http.NewRequestWithContext(r.ctx, http.MethodPost, r.site.Endpoint.String(), strings.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, b, err := r.do(req)
	if err != nil {
		return answer{}, err
	}
	a := answer{http: resp.StatusCode}
	if json.Unmarshal(b, &a.rpc) == nil {
		a.json = true
		_ = json.Unmarshal(a.rpc.Result, &a.call)
	}
	return a, nil
}

func rpcBody(method string, params map[string]any) string {
	meta, _ := params["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	meta[oa.MetaProtocolVersion] = oa.MCPVersion
	meta[oa.MetaClientCapabilities] = map[string]any{"extensions": map[string]any{oa.Extension: map[string]string{"version": "1"}}}
	meta[oa.MetaClientInfo] = map[string]string{"name": "dcp-check", "version": "1"}
	params["_meta"] = meta
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	return strings.TrimSpace(b.String())
}

func callBody(tool string, args any, meta map[string]any) string {
	return rpcBody("tools/call", map[string]any{"name": tool, "arguments": args, "_meta": meta})
}

// plain is a call any MCP client makes.
func (r *run) plain(method string, params map[string]any) (answer, error) {
	h := map[string]string{"MCP-Protocol-Version": oa.MCPVersion, "Mcp-Method": method}
	if n, ok := params["name"].(string); ok {
		h["Mcp-Name"] = n
	}
	return r.post(rpcBody(method, params), h)
}

// signed sends a body as an agent; change makes the signature wrong in one way.
func (r *run) signed(key *oacrypto.Identity, agent, body string, change func(*handsig.Spec)) (answer, error) {
	s := handsig.Spec{Key: key, Agent: agent, Authority: r.site.Endpoint.Host, Path: r.site.Endpoint.EscapedPath(), Body: body, Created: time.Now().Unix()}
	if s.Path == "" {
		s.Path = "/"
	}
	if change != nil {
		change(&s)
	}
	h, _ := handsig.Sign(s)
	h["MCP-Protocol-Version"] = oa.MCPVersion
	return r.post(body, h)
}

// ───────────────────────── level 1: reads ─────────────────────────

func (r *run) discovery(docURL string, resp *http.Response, body []byte) bool {
	const at = "§3"
	if resp.StatusCode != http.StatusOK {
		r.add(Reads, at, "the document is there", Fail, fmt.Sprintf("HTTP %d", resp.StatusCode))
		return false
	}
	r.add(Reads, at, "the document is there", Pass, fmt.Sprintf("%d bytes", len(body)))
	if len(body) > 256<<10 {
		r.add(Reads, "§3.2", "the document is at most 256 KiB", Fail, "readers stop there")
		return false
	}
	if !r.check(Reads, "§4.6", "the document is JSON every parser reads the same way", oacrypto.CheckJSON(body), "") {
		return false
	}
	doc, err := oa.VerifyDocument(body, nil)
	if !r.check(Reads, at, "the document is signed by its own first key", err, "") {
		return false
	}
	r.rep.Name = clean(doc.Name)
	id, _ := oacrypto.NewIdentity(false)
	r.client = &oa.Client{Identity: id, AgentURL: "https://dcp-check.invalid" + oa.WellKnown, PQ: "preferred", HTTP: r.HTTP, Pins: &oa.MemoryPins{}}
	r.site, err = r.client.Discover(r.ctx, docURL) // the rest of §3: its date, its key ids, a safe endpoint
	if !r.check(Reads, "§3.3", "an agent accepts the document: its date, key ids and endpoint", err, "") {
		return false
	}
	r.key, _ = doc.SignKey()
	if tag := resp.Header.Get("ETag"); tag == "" {
		r.add(Reads, at, "an unchanged document costs no body (ETag, 304)", Note, "no ETag")
	} else if again, _, err := r.get(docURL, map[string]string{"If-None-Match": tag}); err != nil || again.StatusCode != http.StatusNotModified {
		r.add(Reads, at, "an unchanged document costs no body (ETag, 304)", Note, "an ETag, and no 304 for it")
	} else {
		r.add(Reads, at, "an unchanged document costs no body (ETag, 304)", Pass, "")
	}
	switch t := resp.TLS; {
	case t == nil:
		r.add(Reads, "§4.0", "TLS 1.3", Note, "plain http on this machine")
	case t.Version < tls.VersionTLS13:
		r.add(Reads, "§4.0", "TLS 1.3", Fail, "an older TLS")
	default:
		r.add(Reads, "§4.0", "TLS 1.3", Pass, "")
		if t.CurveID == tls.X25519MLKEM768 {
			r.add(Reads, "§4.0", "post-quantum key exchange (X25519MLKEM768)", Pass, "")
		} else {
			r.add(Reads, "§4.0", "post-quantum key exchange (X25519MLKEM768)", Note, "not offered; it is a SHOULD")
		}
	}
	return true
}

func (r *run) listing() bool {
	a, err := r.plain("server/discover", map[string]any{})
	if err != nil {
		r.add(Reads, "§10", "the endpoint answers", Fail, err.Error())
		return false
	}
	var d struct {
		Capabilities struct {
			Extensions map[string]json.RawMessage `json:"extensions"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(a.rpc.Result, &d)
	raw, has := d.Capabilities.Extensions[oa.Extension]
	if !has {
		r.add(Reads, "§10", "the endpoint declares the extension", Fail, a.String()+", without "+oa.Extension)
	} else {
		r.add(Reads, "§10", "the endpoint declares the extension", Pass, "")
	}
	var x struct {
		Changes bool `json:"changes"`
	}
	_ = json.Unmarshal(raw, &x)
	r.feed = x.Changes
	_, r.events = d.Capabilities.Extensions[oa.ExtensionEvents]

	a, err = r.plain("tools/list", map[string]any{})
	var l oa.ToolList
	if err == nil && (a.rpc.Error != nil || json.Unmarshal(a.rpc.Result, &l) != nil) {
		err = errors.New(a.String())
	}
	if !r.check(Reads, "§5", "any MCP client can list the tools", err, fmt.Sprintf("%d tools", len(l.Tools))) {
		return false
	}
	r.tools = map[string]oa.ToolDef{}
	var bad []string
	for _, t := range l.Tools {
		var schema map[string]any
		if _, twice := r.tools[t.Name]; twice || t.Name == "" || json.Unmarshal(t.InputSchema, &schema) != nil || schema == nil {
			bad = append(bad, clean(t.Name))
		}
		r.tools[t.Name] = t
	}
	err = nil
	if len(bad) > 0 {
		err = errors.New("repeated, unnamed or without a schema: " + strings.Join(bad, ", "))
	}
	r.check(Reads, "§5", "every tool has one name and a schema", err, "")
	_, sells := r.tools["checkout.start"]
	r.claims[Sells] = sells || slices.Contains(r.site.Doc.Profiles, oa.CommerceProfile)
	if n := r.site.Doc.News; n != nil {
		r.push = n.Carriers
	}
	r.claims[Speaks] = r.feed || r.events || len(r.push) > 0
	return true
}

func (r *run) reading() {
	const name = "a stranger can read something without an account"
	t, ok := r.tools["products.search"]
	if !ok || !t.OAMeta().Public {
		for n, t := range r.tools {
			if t.OAMeta().Public && t.OAMeta().Read {
				r.add(Reads, "§5", name, Pass, "the public tool "+clean(n)+" (listed, not called: this run does not know its arguments)")
				return
			}
		}
		r.add(Reads, "§5", name, Fail, "no tool is marked public and read")
		return
	}
	a, err := r.plain("tools/call", map[string]any{"name": "products.search", "arguments": map[string]any{"q": r.Query, "limit": 5}})
	if err == nil && (a.call.StructuredContent == nil || a.call.StructuredContent.OA != "1" || a.call.StructuredContent.Status != oa.StatusDone) {
		err = fmt.Errorf("products.search answered %s", a)
	}
	if !r.check(Reads, "§6", name, err, "products.search") {
		return
	}
	if !slices.Contains(r.site.Doc.Profiles, oa.CommerceProfile) {
		r.add(Reads, "§9.2", "products in the shared shape", Note, "the document does not name the commerce profile, so its products may have a shape of their own")
		return
	}
	var list struct {
		Products []struct {
			ID    any    `json:"id"`
			Title string `json:"title"`
			Price struct {
				Amount   json.Number `json:"amount"`
				Currency string      `json:"currency"`
			} `json:"price"`
		} `json:"products"`
	}
	d := json.NewDecoder(bytes.NewReader(a.call.StructuredContent.Data))
	d.UseNumber()
	err = d.Decode(&list)
	if err != nil {
		err = errors.New("not product-list@1: a price is {\"amount\", \"currency\"}")
	}
	for _, p := range list.Products {
		if _, e := p.Price.Amount.Int64(); err == nil && (p.ID == nil || p.Title == "" || e != nil || len(p.Price.Currency) != 3) {
			err = fmt.Errorf("product %s: an id, a title and a price as a whole number with its currency are needed", clean(fmt.Sprint(p.ID)))
		}
	}
	if err == nil && len(list.Products) == 0 {
		r.add(Reads, "§9.2", "products in the shared shape", Skip, fmt.Sprintf("no product matched %q; try --query", clean(r.Query)))
		return
	}
	r.check(Reads, "§9.2", "products in the shared shape", err, fmt.Sprintf("%d looked at", len(list.Products)))
}

func (r *run) refusals() {
	expect := func(spec, name string, a answer, err error, good bool) {
		if err == nil && !good {
			err = fmt.Errorf("answered %s", a)
		}
		r.check(Reads, spec, name, err, a.String())
	}
	a, err := r.plain("tools/call", map[string]any{"name": "dcp.check.no_such_tool", "arguments": map[string]any{}})
	expect("§5", "an unknown tool is refused", a, err, a.refused())
	a, err = r.post(`{"jsonrpc":"2.0","id":1,"method":"ping","method":"tools/list","params":{}}`, nil)
	expect("§4.6", "a key twice in one object is refused", a, err, a.code() == oa.CodeParse)
	for n, t := range r.tools {
		if !t.OAMeta().Public {
			a, err = r.plain("tools/call", map[string]any{"name": n, "arguments": map[string]any{}})
			expect("§5", "a private tool is refused without a signature", a, err, a.code() == oa.CodeSessionNeeded)
			break
		}
	}
	old := strings.Replace(rpcBody("tools/list", map[string]any{}), oa.MCPVersion, "1999-01-01", 1)
	a, err = r.post(old, nil)
	expect("§10", "an unknown MCP version is refused with the ones it speaks", a, err, a.code() == oa.CodeUnsupportedVersion)
	a, err = r.post(rpcBody("tools/list", map[string]any{}), map[string]string{"Origin": "https://dcp-check.invalid"})
	expect("§4.7.3", "a browser page of another site is refused", a, err, a.http == http.StatusForbidden)
}

// ───────────────────────── level 2: sells ─────────────────────────

func (r *run) selling() {
	if !r.claims[Sells] {
		return
	}
	var err error
	if !slices.Contains(r.site.Doc.Profiles, oa.CommerceProfile) {
		err = errors.New("the document does not name " + oa.CommerceProfile + ", so an agent that never met this shop cannot know its shapes")
	}
	r.check(Sells, "§9", "the document names the public commerce profile", err, "")

	d, err := r.site.Doc, error(nil)
	if d.Signatures != oa.SigProfile || len(d.SigningKeys) == 0 {
		err = errors.New("no \"signatures\": \"rfc9421\" with signing_keys; the sealed road alone ends on 2027-12-31")
	} else {
		same := false
		for _, k := range d.SigningKeys {
			pub, e := oacrypto.ParseJWK(k)
			if e != nil || oacrypto.Thumbprint(k.X) != k.Kid {
				err = errors.New("a signing key is not an Ed25519 JWK named by its RFC 7638 thumbprint")
			}
			same = same || bytes.Equal(pub, r.key.Ed25519())
		}
		if err == nil && !same {
			err = errors.New("no signing key is the one that signed the document")
		}
	}
	r.check(Sells, "§4.0", "its RFC 9421 keys are published as JWKs", err, "")

	err = nil
	var missing []string
	for _, n := range []string{"products.search", "products.get", "cart.add", "checkout.start"} {
		if _, ok := r.tools[n]; !ok {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		err = errors.New("missing: " + strings.Join(missing, ", "))
	}
	r.check(Sells, "§9.1", "the tools a purchase needs", err, "")
	if t, ok := r.tools["checkout.start"]; ok {
		err = nil
		if m := t.OAMeta(); m.Confirm != "yes" {
			err = errors.New("checkout.start does not say confirm: yes")
		}
		r.check(Sells, "§5", "an order asks for the person's yes", err, "")
	}
	err = nil
	for _, n := range []string{"checkout.start", "checkout.quote", "addresses.add"} {
		if t, ok := r.tools[n]; ok && t.OAMeta().Key != "required" {
			missing, err = append(missing[:0:0], n), fmt.Errorf("%s does not say key: required", n)
			break
		}
	}
	r.check(Sells, "§13.2", "orders and addresses say they need a once-only key", err, "")

	stranger, _ := oacrypto.NewIdentity(false)
	private := r.private()
	a, e := r.signed(stranger, "https://dcp-check.invalid"+oa.WellKnown, callBody(private, map[string]any{}, nil), nil)
	if e == nil && !(a.http == http.StatusUnauthorized || a.rpc.Error != nil || r.reason(a) == "not_trusted") {
		e = fmt.Errorf("a signature of an agent nobody knows answered %s", a)
	}
	r.check(Sells, "§4.0", "a signature of an unknown agent is refused", e, a.String())

	if r.Agent == nil {
		const why = "needs an agent this business accepts: run again with --agent and --key"
		r.add(Sells, "§4.0", "a good signature is accepted, and changed ones refused", Skip, why)
		r.add(Sells, "§13.2", "a repeated order runs once", Skip, why)
		return
	}
	r.signatures(private)
	r.once()
}

func (r *run) reason(a answer) string {
	if a.call.StructuredContent != nil && a.call.StructuredContent.Reason != nil {
		return a.call.StructuredContent.Reason.Code
	}
	return ""
}

// private is a tool a stranger may not call; cart.get when there is one.
func (r *run) private() string {
	for _, n := range []string{"cart.get", "cart.add"} {
		if _, ok := r.tools[n]; ok {
			return n
		}
	}
	return "checkout.start"
}

const guest = "dcp-check-guest-0000000000000000"

func (r *run) signatures(private string) {
	read := rpcBody("tools/list", map[string]any{})
	a, err := r.signed(r.Agent, r.AgentURL, read, nil)
	if err == nil && a.refused() {
		err = fmt.Errorf("answered %s: does this business accept %s?", a, r.AgentURL)
	}
	if !r.check(Sells, "§4.0", "a good signature is accepted", err, "") {
		return
	}
	wrong := func(name string, change func(*handsig.Spec)) {
		a, err := r.signed(r.Agent, r.AgentURL, callBody(private, map[string]any{}, map[string]any{oa.MetaGuest: guest}), change)
		if err == nil && a.http != http.StatusUnauthorized && a.code() != oa.CodeRefused && a.code() != oa.CodeSessionNeeded {
			err = fmt.Errorf("answered %s", a)
		}
		r.check(Sells, "§4.0", name, err, a.String())
	}
	other, _ := oacrypto.NewIdentity(false)
	wrong("the agent's name with another key is refused", func(s *handsig.Spec) { s.Key = other })
	wrong("a changed body is refused", func(s *handsig.Spec) { s.Body += " " })
	wrong("a signature for another shop is refused", func(s *handsig.Spec) { s.Authority = "other.example" })
	wrong("a signature two minutes old is refused", func(s *handsig.Spec) { s.Created -= 120 })
	wrong("a signature that leaves the body out is refused", func(s *handsig.Spec) {
		s.Fields = []string{"@method", "@authority", "@path", "signature-agent"}
	})
	wrong("a signature made for another protocol is refused", func(s *handsig.Spec) { s.Tag = "web-bot-auth" })

	// the very same signed write twice
	body := callBody("cart.add", map[string]any{"productId": "dcp-check-no-such-product", "quantity": 1}, map[string]any{oa.MetaGuest: guest})
	h, _ := handsig.Sign(handsig.Spec{Key: r.Agent, Agent: r.AgentURL, Authority: r.site.Endpoint.Host, Path: r.site.Endpoint.EscapedPath(), Body: body, Created: time.Now().Unix()})
	if _, err = r.post(body, h); err == nil {
		if a, err = r.post(body, h); err == nil && a.http != http.StatusUnauthorized && a.code() != oa.CodeRefused {
			err = fmt.Errorf("the second one answered %s", a)
		}
	}
	r.check(Sells, "§4.0", "a write captured and sent again is refused", err, a.String())
}

// once tries §13.2 with calls that change nothing: a product and an address that do not exist.
func (r *run) once() {
	who := func() map[string]any {
		jws, err := oa.SignClaimsJWS(oa.Claims{Sub: "dcp-check", Via: "business"}, r.Agent, r.site.Endpoint.Host, time.Now())
		if err != nil {
			return map[string]any{}
		}
		return map[string]any{oa.MetaIdentity: jws}
	}
	a, err := r.signed(r.Agent, r.AgentURL, callBody("checkout.start", map[string]any{"addressId": "dcp-check-no-such-address"}, who()), nil)
	switch {
	case err == nil && r.reason(a) == oa.ReasonSignin:
		r.add(Sells, "§13.2", "an order without a once-only key is refused", Skip, "this business asks for a sign-in of its own first")
	default:
		if err == nil && a.code() != oa.CodeIdempotencyRequired {
			err = fmt.Errorf("answered %s, not error %d", a, oa.CodeIdempotencyRequired)
		}
		r.check(Sells, "§13.2", "an order without a once-only key is refused", err, a.String())
	}

	key := oa.NewKey()
	add := func(q int) (answer, error) {
		m := map[string]any{oa.MetaGuest: guest}
		if r.tools["cart.add"].OAMeta().Signin == "yes" {
			m = who() // freshly signed each time, as a real retry is
		}
		m[oa.MetaIdempotency] = key
		return r.signed(r.Agent, r.AgentURL, callBody("cart.add", map[string]any{"productId": "dcp-check-no-such-product", "quantity": q}, m), nil)
	}
	one, err := add(1)
	if err == nil && (one.rpc.Error != nil || one.call.StructuredContent == nil || r.reason(one) == oa.ReasonBusy) {
		r.add(Sells, "§13.2", "the same call with the same key runs once", Skip, "cart.add answered "+one.String())
		return
	}
	if err == nil && r.reason(one) == oa.ReasonSignin {
		r.add(Sells, "§13.2", "the same call with the same key runs once", Skip, "this business asks for a sign-in of its own first")
		return
	}
	var two answer
	if err == nil {
		time.Sleep(1100 * time.Millisecond) // past the second, so the retry's signature and identity are really new ones
		two, err = add(1)
	}
	if err == nil && string(bytes.TrimSpace(two.call.Meta[oa.MetaReplayed])) != "true" {
		err = fmt.Errorf("the retry answered %s and does not say it is the first answer again", two)
	}
	r.check(Sells, "§13.2", "the same call with the same key runs once", err, "")
	if err != nil {
		return
	}
	a, err = add(2)
	if err == nil && a.code() != oa.CodeIdempotencyConflict {
		err = fmt.Errorf("answered %s, not error %d", a, oa.CodeIdempotencyConflict)
	}
	r.check(Sells, "§13.2", "the same key with other arguments is refused", err, a.String())
}

// ───────────────────────── level 3: speaks first ─────────────────────────

func (r *run) speaking() {
	if !r.claims[Speaks] {
		return
	}
	proven := false
	if r.events {
		n, err := r.pollEvents()
		proven = r.check(Speaks, "§15.3", "MCP Events: an agent that never heard of DCP can ask what is new", err, fmt.Sprintf("%d kinds of news", n)) || proven
	}
	if r.site.Doc.News != nil && r.site.Doc.News.Feed != "" {
		n, err := r.readFeed(r.site.Doc.News.Feed)
		proven = r.check(Speaks, "§15.3", "the feed file: every item is signed by this business and public", err, fmt.Sprintf("%d items", n)) || proven
	}
	if r.feed {
		if r.Agent == nil {
			r.add(Speaks, "§8.1", "the change feed", Note, "declared; reading it needs --agent and --key")
		} else {
			proven = r.changes() || proven
		}
	}
	var unseen []string
	for _, c := range r.push {
		switch c {
		case news.CarrierMCPEvents, news.CarrierFeed:
		default:
			unseen = append(unseen, clean(c))
		}
	}
	if len(unseen) > 0 {
		r.add(Speaks, "§15.3", "carriers that go out to the reader", Note, strings.Join(unseen, ", ")+": declared; nobody outside can see them being sent")
	}
	if !proven {
		r.add(Speaks, "§15", "at least one way of telling news was seen working", Skip, "nothing this run could read")
	}
}

func (r *run) pollEvents() (int, error) {
	a, err := r.plain("events/list", map[string]any{})
	if err != nil {
		return 0, err
	}
	var l struct {
		Events []oa.EventType `json:"events"`
	}
	if a.rpc.Error != nil || json.Unmarshal(a.rpc.Result, &l) != nil || len(l.Events) == 0 {
		return 0, fmt.Errorf("events/list answered %s", a)
	}
	for _, e := range l.Events {
		if !slices.Contains(e.Delivery, "poll") {
			continue
		}
		a, err = r.plain("events/poll", map[string]any{"name": e.Name, "arguments": map[string]any{}, "cursor": nil})
		if err != nil {
			return 0, err
		}
		var p oa.EventPage
		if a.rpc.Error != nil || json.Unmarshal(a.rpc.Result, &p) != nil || p.ResultType != oa.ResultComplete {
			return 0, fmt.Errorf("events/poll answered %s", a)
		}
		if len(p.Events) != 0 {
			return 0, errors.New("a poll with no cursor means from now on, and it brought old news")
		}
		return len(l.Events), nil
	}
	return 0, errors.New("no kind of news can be polled")
}

func (r *run) readFeed(raw string) (int, error) {
	if oa.CheckFetchURL(raw) != nil {
		return 0, errors.New("the feed's address is not https")
	}
	// the document may be on the internet and name a feed on this machine: a stranger's document never sends us there
	d, _ := url.Parse(r.rep.URL)
	f, _ := url.Parse(raw)
	if f.Scheme == "http" && d.Scheme != "http" {
		return 0, errors.New("the feed's address points to this machine")
	}
	resp, body, err := r.get(raw, nil)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	es, err := news.ReadFeed(body, r.rep.URL, r.key.Ed25519())
	return len(es), err
}

func (r *run) changes() bool {
	ask := func(cursor string) (oa.ChangesPage, error) {
		a, err := r.signed(r.Agent, r.AgentURL, rpcBody("oa/changes", map[string]any{"cursor": cursor, "limit": 10}), nil)
		var p oa.ChangesPage
		if err == nil && (a.rpc.Error != nil || json.Unmarshal(a.rpc.Result, &p) != nil) {
			err = fmt.Errorf("answered %s", a)
		}
		return p, err
	}
	p, err := ask("")
	if err == nil {
		if q, e := ask("dcp-check-not-a-cursor"); e != nil {
			err = e
		} else if !q.Reset {
			err = errors.New("a cursor from nowhere was continued; it must answer reset")
		}
	}
	return r.check(Speaks, "§8.1", "the change feed", err, fmt.Sprintf("%d changes on the first page", len(p.Changes)))
}

// clean is a stranger's word made safe for a terminal.
func clean(s string) string { return oneLine(s, 80) }

// oneLine keeps one line of plain text: no control characters, no direction marks, at most max characters.
func oneLine(s string, max int) string {
	s = strings.Map(func(c rune) rune {
		if c < 0x20 || (c >= 0x7f && c < 0xa0) || (c >= 0x202A && c <= 0x202E) || (c >= 0x2066 && c <= 0x2069) {
			return -1
		}
		return c
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

// Text is the report for a person.
func (r *Report) Text() string {
	var b strings.Builder
	name := r.Name
	if name == "" {
		name = "(no name)"
	}
	fmt.Fprintf(&b, "%s\n%s\n", name, r.URL)
	for _, l := range Levels {
		res := r.Level(l)
		fmt.Fprintf(&b, "\n%s: %s\n", l, res)
		for _, x := range r.Results {
			if x.Level != l {
				continue
			}
			fmt.Fprintf(&b, "  %-10s  %s", x.Status, x.Name)
			if x.Detail != "" {
				fmt.Fprintf(&b, " (%s)", x.Detail)
			}
			if x.Status == Fail {
				fmt.Fprintf(&b, "  [spec %s]", x.Spec)
			}
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\n%d passed, %d failed, %d not tested\n", r.Passed, r.Failed, r.Skipped)
	return b.String()
}
