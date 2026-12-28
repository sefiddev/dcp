package news

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	httpsig "github.com/remitly-oss/httpsig-go"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

type vectors struct {
	Business struct {
		From string       `json:"from"`
		Seed string       `json:"seed"`
		JWK  oacrypto.JWK `json:"jwk"`
	} `json:"business"`
	Now       int64 `json:"now"`
	Envelopes []struct {
		Name     string          `json:"name"`
		OK       bool            `json:"ok"`
		Envelope json.RawMessage `json:"envelope"`
	} `json:"envelopes"`
	MCP, Webhook struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	Secret string `json:"secret"`
	UCP    struct {
		Checkout string            `json:"checkout"`
		Order    json.RawMessage   `json:"order"`
		Body     json.RawMessage   `json:"body"`
		Headers  map[string]string `json:"headers"`
	} `json:"ucp"`
	Feed json.RawMessage   `json:"feed"`
	Push map[string]string `json:"webpush_rfc8291"`
}

func load(t testing.TB) (vectors, *oacrypto.Identity, ed25519.PublicKey) {
	t.Helper()
	raw, err := os.ReadFile("../../conformance/news-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	seed, _ := hex.DecodeString(v.Business.Seed)
	id, err := oacrypto.IdentityFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	key, err := oacrypto.ParseJWK(v.Business.JWK)
	if err != nil {
		t.Fatal(err)
	}
	return v, id, key
}

func TestVectorsEnvelope(t *testing.T) {
	v, _, key := load(t)
	for _, c := range v.Envelopes {
		_, err := Verify(c.Envelope, v.Business.From, key)
		if (err == nil) != c.OK {
			t.Errorf("%s: %v", c.Name, err)
		}
	}
	e, err := Verify(v.Envelopes[0].Envelope, v.Business.From, key)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := VerifyJWS(e.JWS, v.Business.From, key); err != nil || again.ID != e.ID || again.Text != e.Text || again.About != e.About {
		t.Fatalf("the signature alone gives the envelope back: %+v %v", again, err)
	}
	// a field a later version adds is ignored by the reader and still covered by the signature
	more := bytes.Replace(v.Envelopes[0].Envelope, []byte(`{`), []byte(`{"extra":1,`), 1)
	if _, err := Verify(more, v.Business.From, key); err == nil {
		t.Fatal("a field nobody signed was taken")
	}
}

func first(t testing.TB) (vectors, Envelope, *oacrypto.Identity, ed25519.PublicKey, time.Time) {
	v, id, key := load(t)
	e, err := Verify(v.Envelopes[0].Envelope, v.Business.From, key)
	if err != nil {
		t.Fatal(err)
	}
	return v, e, id, key, time.Unix(v.Now, 0)
}

func TestVectorsCarriers(t *testing.T) {
	v, e, _, key, now := first(t)
	m, err := Webhook(e, v.Webhook.URL, v.Secret, now)
	if err != nil || string(m.Body) != v.Webhook.Body {
		t.Fatalf("webhook body: %v", err)
	}
	for k, want := range v.Webhook.Headers {
		if m.Header.Get(k) != want {
			t.Errorf("webhook %s: %q, want %q", k, m.Header.Get(k), want)
		}
	}
	if m.Header.Get("Webhook-Id") != e.ID {
		t.Error("a plain webhook carries the news's own id, the same on every retry")
	}
	h := http.Header{}
	for k, x := range v.MCP.Headers {
		h.Set(k, x)
	}
	if id, err := CheckWebhook(h, []byte(v.MCP.Body), v.Secret, now); err != nil || id == e.ID {
		t.Fatalf("mcp delivery: %q %v", id, err)
	}
	var o oa.EventOccurrence
	if json.Unmarshal([]byte(v.MCP.Body), &o) != nil || o.EventID != e.ID || o.Name != e.Type || o.Timestamp != e.Time {
		t.Fatalf("mcp occurrence: %+v", o)
	}
	if _, err := Verify(o.Data, e.From, key); err != nil {
		t.Fatal("the envelope inside an MCP event lost its signature")
	}
	body, err := UCPOrder(v.UCP.Order, v.UCP.Checkout)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	_ = json.Unmarshal(body, &a)
	_ = json.Unmarshal(v.UCP.Body, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("ucp order:\n%s\n%s", body, v.UCP.Body)
	}
	got, err := ReadFeed(v.Feed, e.From, key)
	if err != nil || len(got) != 1 || got[0].ID != e.ID {
		t.Fatalf("the feed holds the public news alone: %+v %v", got, err)
	}
}

func TestStandardWebhooksOwnExample(t *testing.T) {
	// the signed content of standard-webhooks.md, computed here with its published secret form
	body := []byte(`{"type":"contact.created","timestamp":"2022-11-03T20:26:10.344522Z","data":{"id":"1f81eb52-5198-4599-803e-771906343485"}}`)
	secret := NewSecret()
	key, err := secretKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1674087231, 0)
	h := http.Header{}
	h.Set("Webhook-Id", "msg_2KWPBgLlAfxdpx2AI54pPJ85f4W")
	h.Set("Webhook-Timestamp", "1674087231")
	h.Set("Webhook-Signature", "v1,AAAA "+standardMAC(key, "msg_2KWPBgLlAfxdpx2AI54pPJ85f4W", "1674087231", body)) // two during a rotation
	if _, err := CheckWebhook(h, body, secret, now); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckWebhook(h, append(body, ' '), secret, now); err == nil {
		t.Fatal("a changed body was taken")
	}
	if _, err := CheckWebhook(h, body, secret, now.Add(6*time.Minute)); err == nil {
		t.Fatal("an old delivery was taken")
	}
	if _, err := CheckWebhook(h, body, NewSecret(), now); err == nil {
		t.Fatal("another secret was taken")
	}
	for _, bad := range []string{"", "whsec_", "whsec_AAAA", "AAAA", "whsec_" + strings.Repeat("A", 200)} {
		if _, err := secretKey(bad); err == nil {
			t.Errorf("secret %q was taken", bad)
		}
	}
}

func TestUCPWebhookSigned(t *testing.T) {
	v, _, key := load(t)
	e, err := Verify(v.Envelopes[1].Envelope, v.Business.From, key)
	if err != nil {
		t.Fatal(err)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	for _, tc := range []struct {
		name string
		k    UCPKey
		spec httpsig.KeySpec
	}{
		{"ES256", UCPKey{"m-1", ec}, httpsig.KeySpec{KeyID: "m-1", Algo: httpsig.Algo_ECDSA_P256_SHA256, PubKey: &ec.PublicKey}},
		{"Ed25519", UCPKey{"m-2", ed}, httpsig.KeySpec{KeyID: "m-2", Algo: httpsig.Algo_ED25519, PubKey: ed.Public()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := UCPOrderWebhook(e, v.UCP.Body, "https://platform.example/webhooks/ucp/orders", "https://books.example/.well-known/ucp", tc.k)
			if err != nil {
				t.Fatal(err)
			}
			for k, want := range v.UCP.Headers {
				if m.Header.Get(k) != want {
					t.Errorf("%s: %q, want %q", k, m.Header.Get(k), want)
				}
			}
			covered := httpsig.Fields("@method", "@authority", "@path", "ucp-agent", "content-digest", "content-type", "webhook-id", "webhook-timestamp")
			check := func(m Message) error {
				req, _ := m.Request(context.Background())
				r, err := httpsig.Verify(req, fixedKey{tc.spec}, httpsig.VerifyProfile{RequiredFields: covered, SignatureLabel: "sig1", AllowedAlgorithms: []httpsig.Algorithm{tc.spec.Algo}})
				if err == nil && !r.Verified {
					err = errors.New("not verified")
				}
				return err
			}
			if err := check(m); err != nil {
				t.Fatal(err)
			}
			m.Header.Set("Webhook-Id", "n_another-one")
			if check(m) == nil {
				t.Fatal("a changed Webhook-Id was taken")
			}
		})
	}
	if _, err := UCPOrderWebhook(e, json.RawMessage(`{"id":"999"}`), "https://p.example/x", "https://b.example/ucp", UCPKey{"k", ec}); err == nil {
		t.Fatal("another order's body was sent under this news")
	}
	back, _ := Verify(v.Envelopes[0].Envelope, v.Business.From, key)
	if _, err := UCPOrderWebhook(back, v.UCP.Body, "https://p.example/x", "https://b.example/ucp", UCPKey{"k", ec}); err == nil {
		t.Fatal("UCP's order webhook carried a product")
	}
	if _, err := UCPOrder(json.RawMessage(`{"id":"1","total":{"currency":"EUR"}}`), "c"); err == nil {
		t.Fatal("an order UCP cannot read was made up")
	}
}

type fixedKey struct{ k httpsig.KeySpec }

func (f fixedKey) FetchByKeyID(context.Context, http.Header, string) (httpsig.KeySpecer, error) {
	return f.k, nil
}
func (f fixedKey) Fetch(context.Context, http.Header, httpsig.MetadataProvider) (httpsig.KeySpecer, error) {
	return f.k, nil
}

func TestWebPush(t *testing.T) {
	v, e, _, key, now := first(t)
	p := v.Push
	priv, _ := unb64url(p["server_private"])
	salt, _ := unb64url(p["salt"])
	eph, err := ecdh.P256().NewPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	var sub PushSubscription
	sub.Keys.P256dh, sub.Keys.Auth = p["p256dh"], p["auth"]
	body, err := pushSeal([]byte(p["plaintext"]), sub, eph, salt)
	if err != nil || base64.RawURLEncoding.EncodeToString(body) != p["body"] {
		t.Fatalf("RFC 8291 Appendix A: %s %v", base64.RawURLEncoding.EncodeToString(body), err)
	}
	sub.Endpoint = "https://push.example/abc"
	vk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	m, err := WebPush(e, sub, VAPID{Key: vk, Contact: "mailto:shop@books.example"}, now)
	if err != nil || len(m.Body) > 4096 || !strings.HasPrefix(m.Header.Get("Authorization"), "vapid t=ey") || len(m.Header.Get("Topic")) != 32 {
		t.Fatalf("push: %+v %v", m.Header, err)
	}
	// the envelope inside survives: what the browser would open, read back with the same text
	text, _ := json.Marshal(pushText{WebPush: 8030, JWS: e.JWS})
	var in pushText
	_ = json.Unmarshal(text, &in)
	if got, err := VerifyJWS(in.JWS, e.From, key); err != nil || got.ID != e.ID {
		t.Fatal(err)
	}
	e.URL = ""
	if _, err := WebPush(e, sub, VAPID{Key: vk, Contact: "mailto:a@b.example"}, now); err == nil {
		t.Fatal("a push with nothing to open")
	}
}

func TestEmail(t *testing.T) {
	v, id, key := load(t)
	e, _ := Verify(v.Envelopes[1].Envelope, v.Business.From, key)
	e.JWS, e.Text, e.Lang = "", "سفارش ۱۰۰۱ در راه است.", "fa"
	e, err := Sign(e, id, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m, err := Email(e, "Example Books <shop@books.example>", "reader@mail.example", "You ordered from us.", "https://books.example/stop/abc")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(m.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject")); s != e.Text {
		t.Fatalf("subject %q", s)
	}
	if msg.Header.Get("Message-ID") != "<"+e.ID+"@books.example>" || msg.Header.Get("List-Unsubscribe-Post") == "" {
		t.Fatalf("headers %v", msg.Header)
	}
	for _, to := range []string{"a@b.example\r\nBcc: x@y.example", "nobody", ""} {
		if _, err := Email(e, "shop@books.example", to, "", "https://books.example/stop"); err == nil {
			t.Errorf("To %q was taken", to)
		}
	}
	if _, err := Email(e, "shop@books.example", "a@b.example", "x\r\nBcc: q@q.example", "https://books.example/stop"); err == nil {
		t.Error("a line break in why was taken")
	}
}

func TestShapeRefusals(t *testing.T) {
	_, e, id, _, now := first(t)
	for name, f := range map[string]func(*Envelope){
		"a line break in the text": func(e *Envelope) { e.Text = "a\r\nb" }, "bidi marks": func(e *Envelope) { e.Text = "a\u202eb" }, "blank text": func(e *Envelope) { e.Text = " " },
		"http link": func(e *Envelope) { e.URL = "http://books.example/" }, "script link": func(e *Envelope) { e.URL = "javascript:alert(1)" }, "no thing": func(e *Envelope) { e.About.ID = "" },
		"a dot in the id": func(e *Envelope) { e.ID = "n_1234567.8" }, "nobody's audience": func(e *Envelope) { e.Audience = "" }, "type with spaces": func(e *Envelope) { e.Type = "Back In" },
		"data that is a list": func(e *Envelope) { e.Data = json.RawMessage(`[1]`) }, "time in words": func(e *Envelope) { e.Time = "today" },
		"too large": func(e *Envelope) { e.Data = json.RawMessage(`{"x":"` + strings.Repeat("a", MaxEnvelope) + `"}`) },
	} {
		x := e
		f(&x)
		if _, err := Sign(x, id, now); err == nil {
			t.Errorf("%s was signed", name)
		}
	}
}

func TestChoose(t *testing.T) {
	_, e, _, _, _ := first(t)
	order := e
	order.About.Kind, order.Audience = "order", Private
	for _, c := range []struct {
		e     Envelope
		takes []string
		want  string
	}{
		{e, []string{CarrierEmail, CarrierWebhook, CarrierDCP}, CarrierDCP},
		{e, []string{CarrierUCPOrder, CarrierWebhook}, CarrierWebhook}, // a product never goes on UCP's order webhook
		{order, []string{CarrierWebhook, CarrierUCPOrder}, CarrierUCPOrder},
		{order, []string{CarrierFeed}, ""}, // one person's order never goes in a public file
		{e, []string{CarrierFeed}, CarrierFeed},
		{e, nil, ""},
	} {
		if got := Choose(c.e, c.takes...); got != c.want {
			t.Errorf("%v: %q, want %q", c.takes, got, c.want)
		}
	}
}

func TestSenderGuards(t *testing.T) {
	_, e, _, _, now := first(t)
	hit := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit++
		switch r.URL.Path {
		case "/busy":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(503)
		case "/gone":
			w.WriteHeader(410)
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/echo":
			_, _ = io.Copy(w, r.Body)
		case "/silent":
		}
	}))
	defer ts.Close()
	secret := NewSecret()
	send := func(s *Sender, url string) Outcome {
		m, err := Webhook(e, url, secret, now)
		if err != nil {
			t.Fatal(err)
		}
		return s.Send(context.Background(), m)
	}
	strict := &Sender{}
	for _, bad := range []string{ts.URL, "http://books.example/x", "https://localhost/x", "https://127.0.0.1/x", "https://[::1]/x", "https://169.254.169.254/latest", "https://10.0.0.5/x", "https://[::ffff:10.0.0.5]/", "https://u:p@books.example/", "file:///etc/passwd", "ftp://a.example/", ""} {
		if o := send(strict, bad); o.Delivered || o.Retry || o.Reason != "unsafe_address" {
			t.Errorf("%q: %+v", bad, o)
		}
	}
	// a name that resolves to this machine passes the look at the URL and is stopped on the connection itself
	if o := send(strict, "https://localtest.localhost/x"); o.Delivered {
		t.Errorf("a name of this machine was reached: %+v", o)
	}
	if hit != 0 {
		t.Fatalf("a private address was reached %d times", hit)
	}
	local := &Sender{AllowLocal: true}
	if o := send(local, ts.URL+"/ok"); !o.Delivered {
		t.Fatalf("%+v", o)
	}
	if o := send(local, ts.URL+"/busy"); !o.Retry || o.After != 7*time.Second || o.Reason != "http_5xx" {
		t.Errorf("busy %+v", o)
	}
	if o := send(local, ts.URL+"/gone"); !o.Gone || o.Retry {
		t.Errorf("gone %+v", o)
	}
	if o := send(local, ts.URL+"/moved"); o.Delivered {
		t.Errorf("a redirect was followed: %+v", o)
	}
	if o := send(local, "https://10.0.0.5/x"); o.Reason != "unsafe_address" {
		t.Errorf("AllowLocal opened a private network: %+v", o)
	}
	sub := MCPSubscription{URL: ts.URL + "/echo", Secret: secret, ID: "sub_1"}
	if err := local.VerifyEndpoint(context.Background(), sub, now); err != nil {
		t.Error(err)
	}
	sub.URL = ts.URL + "/silent"
	if err := local.VerifyEndpoint(context.Background(), sub, now); !errors.Is(err, ErrNotWanted) {
		t.Errorf("an address that said nothing was taken: %v", err)
	}
}

func TestLogAnswersMCPEvents(t *testing.T) {
	_, e, id, _, _ := first(t)
	l := &Log{Max: 3, May: func(agent string, e Envelope) bool { return agent == "https://a.example/x" && e.About.ID == "1001" }}
	ctx := context.Background()
	add := func(typ, thing, aud string) {
		x := Envelope{Type: typ, About: About{Kind: "product", ID: thing}, From: e.From, Audience: aud, Text: "News."}
		x, err := Sign(x, id, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if l.Add(x) != nil || l.Add(x) != nil { // twice is once
			t.Fatal("add")
		}
	}
	poll := func(agent, name, cursor string) oa.EventPage {
		p, err := l.PollEvents(ctx, agent, oa.EventPoll{Name: name, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	add(ProductBack, "1", Public)
	start := poll("", ProductBack, "")
	if len(start.Events) != 0 || start.Cursor == "" {
		t.Fatalf("no cursor means from now on: %+v", start)
	}
	add(ProductBack, "2", Public)
	add(OrderChanged, "1001", Private)
	p := poll("", ProductBack, start.Cursor)
	if len(p.Events) != 1 || p.Truncated {
		t.Fatalf("%+v", p)
	}
	if again := poll("", ProductBack, p.Cursor); len(again.Events) != 0 {
		t.Fatal("the same news twice")
	}
	if x := poll("", OrderChanged, start.Cursor); len(x.Events) != 0 {
		t.Fatal("a plain caller read one person's order")
	}
	if x := poll("https://b.example/x", OrderChanged, start.Cursor); len(x.Events) != 0 {
		t.Fatal("another agent read one person's order")
	}
	if x := poll("https://a.example/x", OrderChanged, start.Cursor); len(x.Events) != 1 {
		t.Fatal("the person's own agent was not told")
	}
	for range 4 {
		add(ProductBack, "3", Public)
	}
	if x := poll("", ProductBack, start.Cursor); !x.Truncated || len(x.Events) != 3 {
		t.Fatalf("a cursor older than the log says so: %+v", x)
	}
	if x := poll("", ProductBack, "zz.1"); !x.Truncated {
		t.Fatal("another log's cursor was taken")
	}
	if x, _ := l.PollEvents(ctx, "", oa.EventPoll{Name: ProductBack, Cursor: start.Cursor, MaxEvents: 2}); !x.HasMore || len(x.Events) != 2 {
		t.Fatalf("%+v", x)
	}
	var rpc *oa.RPCError
	if _, err := l.PollEvents(ctx, "", oa.EventPoll{Name: "nothing"}); !errors.As(err, &rpc) || rpc.Code != oa.CodeNotFound {
		t.Fatal(err)
	}
}

// FuzzVerify: whatever a stranger sends, an envelope that was not signed by the business is never taken.
func FuzzVerify(f *testing.F) {
	v, _, _ := load(f)
	for _, c := range v.Envelopes {
		f.Add([]byte(c.Envelope))
	}
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	f.Fuzz(func(t *testing.T, raw []byte) {
		if _, err := Verify(raw, v.Business.From, other.Public().(ed25519.PublicKey)); err == nil {
			t.Fatalf("taken: %s", raw)
		}
	})
}
