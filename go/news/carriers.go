package news

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	httpsig "github.com/remitly-oss/httpsig-go"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// The carriers' names, as a business's document lists them (spec §15.3), in the order a business prefers them.
const (
	CarrierDCP       = "dcp"
	CarrierMCPEvents = "mcp-events"
	CarrierUCPOrder  = "ucp-order-webhook"
	CarrierWebhook   = "webhook"
	CarrierWebPush   = "web-push"
	CarrierEmail     = "email"
	CarrierFeed      = "feed"
)

// Preference is every carrier, the one that loses least first.
var Preference = []string{CarrierDCP, CarrierMCPEvents, CarrierUCPOrder, CarrierWebhook, CarrierWebPush, CarrierEmail, CarrierFeed}

// Choose picks the first carrier in Preference that the other side takes and this news may travel by; "" for none.
func Choose(e Envelope, takes ...string) string {
	for _, c := range Preference {
		for _, t := range takes {
			if t == c && Fits(e, c) {
				return c
			}
		}
	}
	return ""
}

// Fits says whether this news may travel by a carrier: UCP's webhook carries orders only, and the feed file is for
// everyone, so nothing about one person ever goes there.
func Fits(e Envelope, carrier string) bool {
	switch carrier {
	case CarrierUCPOrder:
		return e.About.Kind == "order"
	case CarrierFeed:
		return e.Audience == Public
	}
	return true
}

// Message is a carrier's result: one HTTP request, not sent yet.
type Message struct {
	Method string
	URL    string
	Header http.Header
	Body   []byte
}

// Request makes the net/http request of a message.
func (m Message) Request(ctx context.Context) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, m.Method, m.URL, bytes.NewReader(m.Body))
	if err != nil {
		return nil, err
	}
	for k, v := range m.Header {
		req.Header[http.CanonicalHeaderKey(k)] = v
	}
	return req, nil
}

func post(url string, body []byte) Message {
	return Message{Method: http.MethodPost, URL: url, Header: http.Header{"Content-Type": {"application/json"}}, Body: body}
}

// ───────────────────────── 1. DCP itself ─────────────────────────

// ReceiveTool is the tool an agent offers to be told news (spec Appendix A): its arguments are the envelope.
const ReceiveTool = "news.receive"

// DCPCall is the news as a call of the agent's own ReceiveTool, for oa.Client.Call on the agent's site, or for
// oa.Server.Tell to an agent that listens. The news's id is the call's idempotency key, so a retry is told once.
func DCPCall(e Envelope) (tool string, args Envelope, key string, err error) {
	return ReceiveTool, e, e.ID, e.ready()
}

// ───────────────────────── 2. MCP Events ─────────────────────────

// MCPOccurrence is the news as MCP Events' EventOccurrence. cursor is the business's position after it, "" for none.
func MCPOccurrence(e Envelope, cursor string) (oa.EventOccurrence, error) {
	if err := e.ready(); err != nil {
		return oa.EventOccurrence{}, err
	}
	data, err := json.Marshal(e)
	return oa.EventOccurrence{EventID: e.ID, Name: e.Type, Timestamp: e.Time, Data: data, Cursor: cursor}, err
}

// MCPPush is the notification that carries it on an open events/stream request (its "data:" frame's JSON).
func MCPPush(e Envelope, cursor string, streamID json.RawMessage) ([]byte, error) {
	o, err := MCPOccurrence(e, cursor)
	if err != nil {
		return nil, err
	}
	type params struct {
		oa.EventOccurrence
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	return json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/events/event",
		"params": params{o, map[string]json.RawMessage{"io.modelcontextprotocol/subscriptionId": streamID}}})
}

// MCPSubscription is one webhook subscription of MCP Events: where to deliver, the client's own secret, and the id the
// business derived for it. Deliver only after VerifyEndpoint (or an allowlist) said the address wants it.
type MCPSubscription struct {
	URL    string
	Secret string // whsec_…
	ID     string
}

// MCPWebhook is MCP Events' webhook delivery. msgID names this message and is kept across its retries; MCP asks that
// it is not made from the event's id, so take a NewID for each news and subscription.
func MCPWebhook(e Envelope, cursor string, sub MCPSubscription, msgID string, now time.Time) (Message, error) {
	o, err := MCPOccurrence(e, cursor)
	if err != nil {
		return Message{}, err
	}
	if sub.ID == "" || msgID == "" || msgID == e.ID {
		return Message{}, errors.New("dcp news: MCP Events needs the subscription's id and a message id of its own")
	}
	body, err := json.Marshal(o)
	if err != nil {
		return Message{}, err
	}
	m := post(sub.URL, body)
	m.Header.Set("X-MCP-Subscription-Id", sub.ID)
	return m, signStandard(&m, sub.Secret, msgID, now)
}

// ───────────────────────── 3. UCP's order webhook ─────────────────────────

// UCPKey signs a UCP webhook: ECDSA P-256 (ES256), the one every UCP platform must verify, or Ed25519 where the
// platform takes it. KeyID is its kid in the business's UCP profile.
type UCPKey struct {
	KeyID string
	Key   crypto.PrivateKey // *ecdsa.PrivateKey or ed25519.PrivateKey
}

// UCPOrderWebhook is UCP's order event: the whole order as it is now, UCP's shape (see UCPOrder), signed with RFC 9421
// as UCP asks. Webhook-Id and Webhook-Timestamp stay the same on a retry: they are the news's own id and time.
func UCPOrderWebhook(e Envelope, order json.RawMessage, webhookURL, profileURL string, key UCPKey) (Message, error) {
	if err := e.ready(); err != nil {
		return Message{}, err
	}
	if !Fits(e, CarrierUCPOrder) {
		return Message{}, errors.New("dcp news: UCP's webhook carries orders only")
	}
	var has struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(order, &has) != nil || has.ID != e.About.ID {
		return Message{}, errors.New("dcp news: the UCP order is not the one the news is about")
	}
	if oa.CheckFetchURL(profileURL) != nil || strings.ContainsAny(profileURL, "\"\\ ") {
		return Message{}, errors.New("dcp news: the UCP profile is an https URL")
	}
	m := post(webhookURL, order)
	m.Header.Set("UCP-Agent", `profile="`+profileURL+`"`)
	m.Header.Set("Webhook-Id", e.ID)
	m.Header.Set("Webhook-Timestamp", strconv.FormatInt(e.at().Unix(), 10))
	var alg httpsig.Algorithm
	switch key.Key.(type) {
	case *ecdsa.PrivateKey:
		alg = httpsig.Algo_ECDSA_P256_SHA256
	case ed25519.PrivateKey:
		alg = httpsig.Algo_ED25519
	default:
		return Message{}, errors.New("dcp news: a UCP key is ECDSA P-256 or Ed25519")
	}
	req, err := m.Request(context.Background())
	if err != nil {
		return Message{}, err
	}
	if err := httpsig.Sign(req, httpsig.SigningProfile{Algorithm: alg,
		Fields:   httpsig.Fields("@method", "@authority", "@path", "ucp-agent", "content-digest", "content-type", "webhook-id", "webhook-timestamp"),
		Metadata: []httpsig.Metadata{httpsig.MetaCreated, httpsig.MetaKeyID},
	}, httpsig.SigningKey{Key: key.Key, MetaKeyID: key.KeyID}); err != nil {
		return Message{}, err
	}
	m.Header = req.Header
	return m, nil
}

// ───────────────────────── 4. A plain signed webhook ─────────────────────────

// Webhook is a Standard Webhooks delivery (standardwebhooks.com): the receiver needs that library, or ten lines of
// HMAC, and nothing of DCP. webhook-id is the news's own id, the same on every retry; now is the attempt's time.
func Webhook(e Envelope, url, secret string, now time.Time) (Message, error) {
	if err := e.ready(); err != nil {
		return Message{}, err
	}
	body, err := json.Marshal(struct {
		Type      string   `json:"type"`
		Timestamp string   `json:"timestamp"`
		Data      Envelope `json:"data"`
	}{e.Type, e.Time, e})
	if err != nil {
		return Message{}, err
	}
	m := post(url, body)
	return m, signStandard(&m, secret, e.ID, now)
}

// NewSecret is a fresh Standard Webhooks secret (32 random bytes).
func NewSecret() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return "whsec_" + base64.StdEncoding.EncodeToString(b[:])
}

func secretKey(secret string) ([]byte, error) {
	s, ok := strings.CutPrefix(secret, "whsec_")
	k, err := base64.StdEncoding.DecodeString(s)
	if !ok || err != nil || len(k) < 24 || len(k) > 64 {
		return nil, errors.New("dcp news: a webhook secret is whsec_ and the base64 of 24 to 64 random bytes")
	}
	return k, nil
}

func standardMAC(key []byte, id, ts string, body []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(id + "." + ts + "."))
	h.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func signStandard(m *Message, secret, id string, now time.Time) error {
	key, err := secretKey(secret)
	if err != nil {
		return err
	}
	if !idForm.MatchString(id) {
		return errors.New("dcp news: a message id is 8 to 64 letters, digits, - or _")
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	m.Header.Set("Webhook-Id", id)
	m.Header.Set("Webhook-Timestamp", ts)
	m.Header.Set("Webhook-Signature", standardMAC(key, id, ts, m.Body))
	return nil
}

// CheckWebhook is the receiver's side of a Standard Webhooks delivery: the signature, and a time within 5 minutes. It
// gives the webhook-id, which the receiver remembers so that a retry counts once.
func CheckWebhook(h http.Header, body []byte, secret string, now time.Time) (id string, err error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	id, ts := h.Get("Webhook-Id"), h.Get("Webhook-Timestamp")
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || id == "" || now.Sub(time.Unix(t, 0)).Abs() > 5*time.Minute {
		return "", fmt.Errorf("%w: webhook time", ErrNews)
	}
	want := []byte(standardMAC(key, id, ts, body))
	for _, got := range strings.Fields(h.Get("Webhook-Signature")) {
		if subtle.ConstantTimeCompare([]byte(got), want) == 1 {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: webhook signature", ErrNews)
}

// ───────────────────────── 6. Email ─────────────────────────

// Mail is one email, ready for the business's own mail server.
type Mail struct {
	From, To string
	Bytes    []byte // RFC 5322, CRLF lines
}

// Email is the news as a plain-text message to one person: the sentence, the link, why they get it and how to stop.
// unsubscribe is an https page that takes RFC 8058's one-click POST. A person reads it; no signature of ours survives,
// so the business's own DKIM is what vouches for it.
func Email(e Envelope, from, to, why, unsubscribe string) (Mail, error) {
	if err := e.ready(); err != nil {
		return Mail{}, err
	}
	f, err := mail.ParseAddress(from)
	if err != nil {
		return Mail{}, errors.New("dcp news: bad From address")
	}
	t, err := mail.ParseAddress(to)
	if err != nil {
		return Mail{}, errors.New("dcp news: bad To address")
	}
	if oa.CheckFetchURL(unsubscribe) != nil || strings.ContainsAny(unsubscribe, "<> \r\n") {
		return Mail{}, errors.New("dcp news: an email needs an https page to stop them on")
	}
	if !oneLine(why) {
		return Mail{}, errors.New("dcp news: why is one plain line")
	}
	var b bytes.Buffer
	head := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	head("From", f.String())
	head("To", t.String())
	head("Subject", mime.QEncoding.Encode("utf-8", e.Text))
	head("Date", e.at().UTC().Format(time.RFC1123Z))
	head("Message-ID", "<"+e.ID+"@"+hostOf(e.From)+">") // the same id on a retry: a mail server keeps one
	head("Auto-Submitted", "auto-generated")
	head("List-Unsubscribe", "<"+unsubscribe+">")
	head("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	if e.Lang != "" {
		head("Content-Language", e.Lang)
	}
	head("MIME-Version", "1.0")
	head("Content-Type", "text/plain; charset=utf-8")
	head("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	text := e.Text + "\r\n"
	if e.URL != "" {
		text += "\r\n" + e.URL + "\r\n"
	}
	if why != "" {
		text += "\r\n" + why + "\r\n"
	}
	text += unsubscribe + "\r\n"
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(text))
	_ = q.Close()
	return Mail{From: f.Address, To: t.Address, Bytes: b.Bytes()}, nil
}

// ───────────────────────── 7. The feed file ─────────────────────────

// FeedItem is one entry of a JSON Feed 1.1; "_dcp" is the signed envelope, under JSON Feed's own rule for extensions.
type FeedItem struct {
	ID            string   `json:"id"`
	URL           string   `json:"url,omitempty"`
	ContentText   string   `json:"content_text"`
	DatePublished string   `json:"date_published"`
	Language      string   `json:"language,omitempty"`
	Tags          []string `json:"tags"`
	DCP           Envelope `json:"_dcp"`
}

// Feed is a JSON Feed 1.1 (jsonfeed.org), served as application/feed+json.
type Feed struct {
	Version     string     `json:"version"`
	Title       string     `json:"title"`
	HomePageURL string     `json:"home_page_url"`
	FeedURL     string     `json:"feed_url"`
	Items       []FeedItem `json:"items"`
}

// FeedType is the feed file's content type.
const FeedType = "application/feed+json"

// FeedFile is the public news as a file any feed reader opens, newest first. Private news is left out here as well,
// whatever the caller passed.
func FeedFile(title, home, self string, news []Envelope) ([]byte, error) {
	f := Feed{Version: "https://jsonfeed.org/version/1.1", Title: title, HomePageURL: home, FeedURL: self, Items: []FeedItem{}}
	for i := len(news) - 1; i >= 0; i-- {
		e := news[i]
		if e.ready() != nil || !Fits(e, CarrierFeed) {
			continue
		}
		f.Items = append(f.Items, FeedItem{ID: e.ID, URL: e.URL, ContentText: e.Text, DatePublished: e.Time, Language: e.Lang, Tags: []string{e.Type}, DCP: e})
	}
	return json.Marshal(f)
}

// ReadFeed verifies every item of a feed file against the business's key and gives the envelopes, newest first. One
// bad item fails the file: it was not written by this business as it stands.
func ReadFeed(body []byte, from string, key ed25519.PublicKey) ([]Envelope, error) {
	var f struct {
		Version string `json:"version"`
		Items   []struct {
			ID  string          `json:"id"`
			DCP json.RawMessage `json:"_dcp"`
		} `json:"items"`
	}
	if oacrypto.CheckJSON(body) != nil || json.Unmarshal(body, &f) != nil || !strings.HasPrefix(f.Version, "https://jsonfeed.org/version/1") {
		return nil, fmt.Errorf("%w: not a JSON Feed", ErrNews)
	}
	out := []Envelope{}
	for _, it := range f.Items {
		if len(it.DCP) == 0 {
			continue // an ordinary post beside the news
		}
		e, err := Verify(it.DCP, from, key)
		if err != nil {
			return nil, err
		}
		if e.Audience != Public || e.ID != it.ID {
			return nil, fmt.Errorf("%w: a feed item that is not public news", ErrNews)
		}
		out = append(out, e)
	}
	return out, nil
}
