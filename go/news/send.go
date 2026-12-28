package news

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// Outcome is what came of one attempt. It never holds the other side's body or status line: an address a stranger chose
// must not become a way to read what stands behind it.
type Outcome struct {
	Delivered bool
	Retry     bool          // worth another attempt, after After
	After     time.Duration // what the receiver asked for (Retry-After), capped at a day; 0 for none
	Gone      bool          // the address is no longer wanted (404 or 410): stop sending there (MCP Events: only this piece)
	Reason    string        // "", "unsafe_address", "no_answer", "http_4xx", "http_5xx"
}

// Schedule is how long to wait before each next attempt; after the last one the news is given up, and the reader finds
// it in the change feed or the feed file. A business keeps its own queue: this package holds no timers.
var Schedule = []time.Duration{5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour}

// Sender delivers messages. The addresses come from strangers who asked to be told, so every one passes
// oa.CheckDeliveryURL, and the default client is oa.SafeHTTPClient, which checks the resolved address on the connection
// itself and follows no redirect. A client given in HTTP must keep the same two promises.
type Sender struct {
	HTTP *http.Client
	// AllowLocal lets a message go to this very machine (http://127.0.0.1): for trying things out, never in production
	AllowLocal bool

	once sync.Once
	own  *http.Client
}

func (s *Sender) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	s.once.Do(func() { s.own = oa.SafeHTTPClient(10 * time.Second) })
	return s.own
}

func (s *Sender) safe(raw string) error {
	if s.AllowLocal {
		if u, err := url.Parse(raw); err == nil && u.Scheme == "http" {
			return oa.CheckFetchURL(raw) // plain http passes there only for this machine
		}
	}
	return oa.CheckDeliveryURL(raw)
}

// Send makes one attempt.
func (s *Sender) Send(ctx context.Context, m Message) Outcome {
	o, _ := s.send(ctx, m, 0)
	return o
}

func (s *Sender) send(ctx context.Context, m Message, read int64) (Outcome, []byte) {
	if s.safe(m.URL) != nil {
		return Outcome{Reason: "unsafe_address"}, nil
	}
	req, err := m.Request(ctx)
	if err != nil {
		return Outcome{Reason: "unsafe_address"}, nil
	}
	resp, err := s.client().Do(req)
	if errors.Is(err, oa.ErrUnsafeURL) {
		return Outcome{Reason: "unsafe_address"}, nil
	}
	if err != nil {
		return Outcome{Retry: true, Reason: "no_answer"}, nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, read))
	var after time.Duration
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		after = min(time.Duration(min(n, 86400))*time.Second, 24*time.Hour)
	}
	switch c := resp.StatusCode; {
	case c >= 200 && c < 300:
		return Outcome{Delivered: true}, body
	case c == http.StatusGone || c == http.StatusNotFound:
		return Outcome{Gone: true, Reason: "http_4xx"}, nil
	case c == http.StatusRequestTimeout || c == http.StatusTooEarly || c == http.StatusTooManyRequests:
		return Outcome{Retry: true, After: after, Reason: "http_4xx"}, nil
	case c >= 500:
		return Outcome{Retry: true, After: after, Reason: "http_5xx"}, nil
	}
	return Outcome{Reason: "http_4xx"}, nil // a redirect or a plain refusal: the same request would be refused again
}

// ErrNotWanted is an address that did not say it wants deliveries.
var ErrNotWanted = errors.New("dcp news: the address did not answer the challenge")

// VerifyEndpoint asks an address whether it wants deliveries, as MCP Events requires before the first one: a signed
// challenge that the receiver echoes. Without it, anyone could point a business's news at somebody else's server.
func (s *Sender) VerifyEndpoint(ctx context.Context, sub MCPSubscription, now time.Time) error {
	var n [24]byte
	_, _ = rand.Read(n[:])
	challenge := base64.RawURLEncoding.EncodeToString(n[:])
	body, _ := json.Marshal(map[string]string{"type": "verification", "challenge": challenge})
	m := post(sub.URL, body)
	m.Header.Set("X-MCP-Subscription-Id", sub.ID)
	if err := signStandard(&m, sub.Secret, "msg_verification_"+challenge[:16], now); err != nil {
		return err
	}
	o, got := s.send(ctx, m, 4096)
	var echo struct {
		Challenge string `json:"challenge"`
	}
	if !o.Delivered || json.Unmarshal(got, &echo) != nil || subtle.ConstantTimeCompare([]byte(echo.Challenge), []byte(challenge)) != 1 {
		return ErrNotWanted
	}
	return nil
}
