package oa

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sefiddev/open-action-protocol/go/oacrypto"
)

// Pins keeps the signing key each business showed on first contact (spec §3, trust).
type Pins interface {
	Pin(site string) (oacrypto.PublicIdentity, bool)
	Keep(site string, key oacrypto.PublicIdentity)
}

// MemoryPins is an in-process Pins.
type MemoryPins struct {
	mu sync.Mutex
	m  map[string]oacrypto.PublicIdentity
}

// Pin gives the kept key.
func (p *MemoryPins) Pin(site string) (oacrypto.PublicIdentity, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k, ok := p.m[site]
	return k, ok
}

// Keep keeps a key.
func (p *MemoryPins) Keep(site string, key oacrypto.PublicIdentity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]oacrypto.PublicIdentity{}
	}
	p.m[site] = key
}

// Client is an agent speaking Open Action to businesses.
type Client struct {
	Identity *oacrypto.Identity
	AgentURL string // the agent's own discovery URL, which businesses pin
	PQ       string // the agent's own stance: "required", "preferred" or "none"
	HTTP     *http.Client
	Pins     Pins
	Now      func() time.Time

	mu       sync.Mutex
	sites    map[string]*Site
	nextID   atomic.Int64
	sessions map[string]*oacrypto.Session
	claims   map[string]signedClaims
}

type signedClaims struct {
	body  json.RawMessage
	until time.Time
}

// claimsFor signs the person's identity for a business once and reuses it for most of its 300 s life: one ML-DSA
// signature per person per business every four minutes instead of one per call. It only travels sealed.
func (c *Client) claimsFor(aud string, who Claims) (json.RawMessage, error) {
	key := aud + "\x00" + who.Sub + "\x00" + who.Phone + "\x00" + who.Email + "\x00" + who.Via
	now := c.now()
	c.mu.Lock()
	hit, ok := c.claims[key]
	c.mu.Unlock()
	if ok && now.Before(hit.until) {
		return hit.body, nil
	}
	body, err := SignClaims(who, c.Identity, aud, now)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.claims == nil || len(c.claims) > 100_000 {
		c.claims = map[string]signedClaims{}
	}
	c.claims[key] = signedClaims{body, now.Add(MaxIdentityLife - 60*time.Second)}
	c.mu.Unlock()
	return body, nil
}

// Site is a business as the client knows it.
type Site struct {
	URL      string // the discovery URL
	Doc      *Document
	Endpoint *url.URL
	Fetched  time.Time
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// ErrKeyChanged is a business whose key changed without being signed by the pinned key; its owner must confirm it.
var ErrKeyChanged = errors.New("open action: the business's key changed; confirm it in the panel")

// Discover reads and checks a business's discovery document. docURL is the full URL of the document (usually
// https://<host>/.well-known/open-action.json). A document is kept for an hour.
func (c *Client) Discover(ctx context.Context, docURL string) (*Site, error) {
	c.mu.Lock()
	if s, ok := c.sites[docURL]; ok && c.now().Sub(s.Fetched) < time.Hour {
		c.mu.Unlock()
		return s, nil
	}
	c.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, docURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open action: discovery: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	if err != nil {
		return nil, err
	}
	var pinned *oacrypto.PublicIdentity
	if c.Pins != nil {
		if k, ok := c.Pins.Pin(docURL); ok {
			pinned = &k
		}
	}
	doc, err := VerifyDocument(body, pinned)
	if err != nil {
		if pinned != nil {
			return nil, ErrKeyChanged
		}
		return nil, err
	}
	ep, err := url.Parse(doc.Endpoint)
	if err != nil || ep.Host == "" {
		return nil, errors.New("open action: discovery has no endpoint")
	}
	if c.Pins != nil {
		if k, err := doc.SignKey(); err == nil {
			c.Pins.Keep(docURL, k)
		}
	}
	s := &Site{URL: docURL, Doc: doc, Endpoint: ep, Fetched: c.now()}
	c.mu.Lock()
	if c.sites == nil {
		c.sites = map[string]*Site{}
	}
	if old, had := c.sites[docURL]; had && old.Doc.Sig != doc.Sig {
		delete(c.sessions, docURL)
	}
	c.sites[docURL] = s
	c.mu.Unlock()
	return s, nil
}

// session gives the open session with a site, opening one when there is none or it is near its end.
func (c *Client) session(ctx context.Context, s *Site, fresh bool) (*oacrypto.Session, error) {
	c.mu.Lock()
	sess := c.sessions[s.URL]
	c.mu.Unlock()
	if sess != nil && !fresh && sess.Expires.Sub(c.now()) > 5*time.Minute {
		return sess, nil
	}
	hybrid, err := oacrypto.NeedHybrid(c.PQ, c.Identity.Hybrid(), s.Doc.PQ, s.Doc.HybridKeys())
	if err != nil {
		return nil, err
	}
	kid, kem, err := s.Doc.KEMKey(hybrid)
	if err != nil {
		return nil, err
	}
	p, err := oacrypto.OpenSession(c.Identity, c.AgentURL, kid, kem, hybrid, c.now())
	if err != nil {
		return nil, err
	}
	var ans oacrypto.OpenAnswer
	if err := c.plain(ctx, s, "oa/session.open", p.Request(), &ans); err != nil {
		c.dropSite(s.URL) // the document may be old (a key rotated); the next call reads it again
		return nil, err
	}
	business, err := s.Doc.SignKey()
	if err != nil {
		return nil, err
	}
	if sess, err = p.Finish(ans, business, c.now()); err != nil {
		c.dropSite(s.URL)
		return nil, err
	}
	c.mu.Lock()
	if c.sessions == nil {
		c.sessions = map[string]*oacrypto.Session{}
	}
	c.sessions[s.URL] = sess
	c.mu.Unlock()
	return sess, nil
}

// ClientName and ClientVersion are what the client says it is (MCP clientInfo).
var (
	ClientName    = "open-action-go"
	ClientVersion = "1"
)

// request builds one JSON-RPC request; MCP's own methods carry the protocol version, the client's capabilities
// (with this extension) and its name in _meta, as MCP 2026-07-28 asks of every request.
func (c *Client) request(method string, params any) ([]byte, error) {
	p, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	if mcpMethods[method] {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(p, &m); err != nil {
			return nil, err
		}
		meta := map[string]json.RawMessage{}
		if old, has := m["_meta"]; has {
			_ = json.Unmarshal(old, &meta)
		}
		meta[MetaProtocolVersion] = raw(MCPVersion)
		meta[MetaClientCapabilities] = raw(map[string]any{"extensions": map[string]any{Extension: map[string]string{"version": "1"}}})
		meta[MetaClientInfo] = raw(map[string]string{"name": ClientName, "version": ClientVersion})
		m["_meta"] = raw(meta)
		if p, err = json.Marshal(m); err != nil {
			return nil, err
		}
	}
	id := strconv.FormatInt(c.nextID.Add(1), 10)
	return json.Marshal(Request{JSONRPC: "2.0", ID: json.RawMessage(id), Method: method, Params: p})
}

// headerValue is an MCP header value: as it is when plain ASCII, else =?base64?…?= (streamable-http).
func headerValue(v string) string {
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] > 0x7e {
			return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
		}
	}
	return v
}

func decode(body []byte, out any) error {
	var resp Response
	if err := json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("open action: bad answer: %w", err)
	}
	if resp.Error != nil {
		return resp.Error
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(resp.Result, out)
}

func (c *Client) post(ctx context.Context, s *Site, body []byte, header http.Header) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("MCP-Protocol-Version", MCPVersion)
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8*MaxBody))
	return resp, out, err
}

// plain sends one unsealed message (discovery, the handshake, public tools).
func (c *Client) plain(ctx context.Context, s *Site, method string, params, out any) error {
	body, err := c.request(method, params)
	if err != nil {
		return err
	}
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}, "Mcp-Method": {method}}
	if pm, ok := params.(CallParams); ok && method == "tools/call" {
		h.Set("Mcp-Name", headerValue(pm.Name))
	}
	_, resp, err := c.post(ctx, s, body, h)
	if err != nil {
		return err
	}
	return decode(resp, out)
}

// sealed sends one sealed message, opening a session first, and once more on a fresh session when the business
// forgot the old one.
func (c *Client) sealed(ctx context.Context, s *Site, method string, params, out any) error {
	body, err := c.request(method, params)
	if err != nil {
		return err
	}
	for try := 0; try < 2; try++ {
		sess, err := c.session(ctx, s, try > 0)
		if err != nil {
			return err
		}
		m, err := sess.Seal(http.MethodPost, s.Endpoint.Path, body, c.now())
		if err != nil {
			return err
		}
		h := http.Header{"Content-Type": {SealedType}, "Oa-Session": {m.Session}, "Oa-Nonce": {m.Nonce}, "Oa-Time": {strconv.FormatInt(m.Time, 10)}}
		resp, rb, err := c.post(ctx, s, m.Body, h)
		if err != nil {
			return err
		}
		if resp.Header.Get("Content-Type") != SealedType {
			err := decode(rb, out)
			var rpc *RPCError
			if errors.As(err, &rpc) && rpc.Code == CodeSessionUnknown && try == 0 {
				continue
			}
			if err == nil {
				return errors.New("open action: a sealed call got a plain answer")
			}
			return err
		}
		t, _ := strconv.ParseInt(resp.Header.Get("OA-Time"), 10, 64)
		plain, err := sess.Open(http.MethodPost, s.Endpoint.Path, oacrypto.Sealed{Session: resp.Header.Get("OA-Session"), Nonce: resp.Header.Get("OA-Nonce"), Time: t, Body: rb}, nil, c.now())
		if err != nil {
			return err
		}
		return decode(plain, out)
	}
	return errors.New("open action: session refused twice")
}

// CallOptions are the extras of one tool call.
type CallOptions struct {
	Identity  *Claims // the signed-in person; signed by the client for this business
	Guest     string  // the guest cart handle when there is no identity
	IfVersion string
	Inputs    map[string]json.RawMessage // by the keys of the InputRequiredResult: {"action":"accept","content":{…}}
	State     string                     // the requestState it came with
	Plain     bool                       // a public tool with no session, as plain MCP
}

// Call calls a tool and gives its result: an envelope, or the missing-input form.
func (c *Client) Call(ctx context.Context, s *Site, tool string, args any, o CallOptions) (*CallResult, error) {
	p := CallParams{Name: tool, Arguments: raw(args), InputResponses: o.Inputs, RequestState: o.State, Meta: map[string]json.RawMessage{}}
	if p.Arguments == nil {
		p.Arguments = json.RawMessage(`{}`)
	}
	if o.IfVersion != "" {
		p.Meta[Extension] = raw(map[string]string{"ifVersion": o.IfVersion})
	}
	if o.Guest != "" && o.Identity == nil {
		p.Meta[MetaGuest] = raw(o.Guest)
	}
	if o.Identity != nil {
		claims, err := c.claimsFor(s.Endpoint.Host, *o.Identity)
		if err != nil {
			return nil, err
		}
		p.Meta[MetaIdentity] = claims
	}
	var res CallResult
	var err error
	if o.Plain && o.Identity == nil {
		err = c.plain(ctx, s, "tools/call", p, &res)
	} else {
		err = c.sealed(ctx, s, "tools/call", p, &res)
	}
	if err != nil {
		return nil, err
	}
	if res.ResultType == "" && res.StructuredContent == nil {
		return nil, errors.New("open action: a tool answered with no envelope")
	}
	return &res, nil
}

// Tools lists a site's tools.
func (c *Client) Tools(ctx context.Context, s *Site) (ToolList, error) {
	var l ToolList
	return l, c.sealed(ctx, s, "tools/list", map[string]any{}, &l)
}

// Resources lists a site's knowledge.
func (c *Client) Resources(ctx context.Context, s *Site, cursor string) (ResourceList, error) {
	var l ResourceList
	return l, c.sealed(ctx, s, "resources/list", map[string]any{"cursor": cursor}, &l)
}

// Read reads one knowledge item; with ifVersion an unchanged item answers NotModified.
func (c *Client) Read(ctx context.Context, s *Site, uri, ifVersion string) (ReadResult, error) {
	p := map[string]any{"uri": uri}
	if ifVersion != "" {
		p["_meta"] = map[string]any{Extension: map[string]string{"ifVersion": ifVersion}}
	}
	var r ReadResult
	return r, c.sealed(ctx, s, "resources/read", p, &r)
}

// Changes reads the change feed after cursor.
func (c *Client) Changes(ctx context.Context, s *Site, cursor string, limit int) (ChangesPage, error) {
	var p ChangesPage
	return p, c.sealed(ctx, s, "oa/changes", map[string]any{"cursor": cursor, "limit": limit}, &p)
}

func (c *Client) dropSite(siteURL string) {
	c.mu.Lock()
	delete(c.sites, siteURL)
	c.mu.Unlock()
}

// Forget drops the session with a site (on a key change or a sign-out of the agent).
func (c *Client) Forget(siteURL string) {
	c.mu.Lock()
	delete(c.sessions, siteURL)
	delete(c.sites, siteURL)
	c.mu.Unlock()
}
