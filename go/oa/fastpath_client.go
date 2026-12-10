package oa

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/sefiddev/dcp/go/oacrypto"
)

// NewKey is a fresh idempotency key (128 random bits).
func NewKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return b64url.EncodeToString(b)
}

func (c *Client) hasSession(s *Site) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	sess := c.sessions[s.URL]
	return sess != nil && sess.Expires.Sub(c.now()) > 5*time.Minute
}

// hello opens a session with a DCP 1.0 business in one round trip (§13.1). When first is a request, it rides the
// hello sealed under the first flight's key, and answered says whether the business ran it (out holds its answer);
// a business that would not run it there leaves the session open and answered false.
func (c *Client) hello(ctx context.Context, s *Site, first []byte, out any) (answered bool, err error) {
	hybrid, err := oacrypto.NeedHybrid(c.PQ, c.Identity.Hybrid(), s.Doc.PQ, s.Doc.HybridKeys())
	if err != nil {
		return false, err
	}
	kid, kem, err := s.Doc.KEMKey(hybrid)
	if err != nil {
		return false, err
	}
	now := c.now()
	p, err := oacrypto.StartHello(c.Identity, c.AgentURL, kid, kem, hybrid, now)
	if err != nil {
		return false, err
	}
	params := helloParams{Hello: raw(p.Request())}
	if first != nil {
		m, err := p.Early().Seal(http.MethodPost, s.Endpoint.Path, first, now)
		if err != nil {
			return false, err
		}
		params.Early = &sealedPart{Nonce: m.Nonce, Time: m.Time, Body: b64url.EncodeToString(m.Body)}
	}
	var res helloResult
	if err := c.plain(ctx, s, "dcp/hello", params, &res); err != nil {
		c.dropSite(s.URL) // the document may be old (a key rotated); the next call reads it again
		return false, err
	}
	// the confirmation proves the answer came from the holder of the pinned session key
	sess, err := p.Finish(res.Answer, c.now())
	if err != nil {
		c.dropSite(s.URL)
		return false, err
	}
	c.mu.Lock()
	if c.sessions == nil {
		c.sessions = map[string]*oacrypto.Session{}
	}
	c.sessions[s.URL] = sess
	c.mu.Unlock()
	if first == nil || res.Early == nil {
		return false, nil
	}
	body, err := b64url.DecodeString(res.Early.Body)
	if err != nil {
		return false, errors.New("dcp: bad early answer")
	}
	plain, err := sess.Open(http.MethodPost, s.Endpoint.Path, oacrypto.Sealed{Session: sess.ID, Nonce: res.Early.Nonce, Time: res.Early.Time, Body: body}, nil, c.now())
	if err != nil {
		return false, err
	}
	err = decode(plain, out)
	var rpc *RPCError
	if errors.As(err, &rpc) && rpc.Code == CodeEarlyRefused {
		return false, nil
	}
	return true, err
}

// Pipeline runs several calls in one round trip (§13.3). A later step may read an earlier step's result with
// From. It stops at the first step that is not done; the results say how far it went. With an idempotency key in
// the options, each step is kept under its own key, so a retried pipeline runs nothing twice.
func (c *Client) Pipeline(ctx context.Context, s *Site, steps []Step, o CallOptions) ([]StepResult, error) {
	if s.Doc.DCP != "1" {
		return nil, errors.New("dcp: this business does not speak pipelines")
	}
	p := pipelineParams{Steps: steps, Meta: map[string]json.RawMessage{}}
	if o.Guest != "" && o.Identity == nil {
		p.Meta[MetaGuest] = raw(o.Guest)
	}
	if o.IdempotencyKey != "" {
		p.Meta[MetaIdempotency] = raw(o.IdempotencyKey)
	}
	var res PipelineResult
	if o.Identity == nil {
		if err := c.sealed(ctx, s, "dcp/pipeline", p, &res); err != nil {
			return nil, err
		}
		return res.Steps, nil
	}
	for try := 0; try < 2; try++ {
		claims, key, ref, err := c.claimsFor(s.Endpoint.Host, s.URL, *o.Identity)
		if err != nil {
			return nil, err
		}
		if ref != "" && try == 0 {
			p.Meta[MetaIdentity] = raw(identityRef{ref})
		} else {
			p.Meta[MetaIdentity] = claims
		}
		res = PipelineResult{}
		if err := c.sealed(ctx, s, "dcp/pipeline", p, &res); err != nil {
			return nil, err
		}
		// a business that lost the reference says so on the first step; send the identity itself, once
		if len(res.Steps) > 0 && res.Steps[0].Error != nil && res.Steps[0].Error.Code == CodeIdentityUnknown && try == 0 {
			c.forgetRef(key, s.URL)
			continue
		}
		for _, st := range res.Steps {
			if st.Result != nil {
				if got := refOf(st.Result.Meta[MetaIdentity]); got != "" {
					c.keepRef(key, s.URL, claims, got)
				}
			}
		}
		break
	}
	return res.Steps, nil
}

// From is a pipeline argument that stands for a value in an earlier step's result data (a JSON Pointer).
func From(step, path string) map[string]string { return map[string]string{"$from": step, "path": path} }

// Listen takes the business's calls down the agent's own session (§13.5), for an agent with no endpoint. handle
// runs each call and gives its result; Listen goes on until ctx ends or the business refuses.
func (c *Client) Listen(ctx context.Context, s *Site, handle func(ctx context.Context, name string, args json.RawMessage) *CallResult) error {
	if s.Doc.DCP != "1" {
		return errors.New("dcp: this business does not speak listen")
	}
	var p listenParams
	p.Wait = int(MaxListen / time.Second)
	for ctx.Err() == nil {
		var res ListenResult
		if err := c.sealed(ctx, s, "dcp/listen", p, &res); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		p.Results = p.Results[:0]
		for _, call := range res.Calls {
			r := handle(ctx, call.Name, call.Arguments)
			if r == nil {
				r = Answer(Refused(ReasonRefused, "Not done."))
			}
			p.Results = append(p.Results, struct {
				ID     string      `json:"id"`
				Result *CallResult `json:"result"`
			}{call.ID, r})
		}
	}
	return nil
}
