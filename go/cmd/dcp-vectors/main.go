// Command dcp-vectors writes the shared vectors of the standard road and of news (../conformance/rfc9421-vectors.json
// and ../conformance/news-vectors.json) from fixed, public test seeds. The keys in them protect nothing.
//
//	cd go && go run ./cmd/dcp-vectors
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sefiddev/dcp/go/internal/handsig"
	"github.com/sefiddev/dcp/go/news"
	"github.com/sefiddev/dcp/go/oacrypto"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func seed(b byte) []byte {
	s := make([]byte, 32)
	for i := range s {
		s[i] = b + byte(i)
	}
	return s
}

func write(path string, v any) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(v); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote", path)
}

type request struct {
	Method    string            `json:"method"`
	Authority string            `json:"authority"`
	Path      string            `json:"path"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
}

type signed struct {
	Name    string  `json:"name"`
	OK      bool    `json:"ok"`
	Why     string  `json:"why,omitempty"`
	Now     int64   `json:"now"`
	Request request `json:"request"`
	Base    string  `json:"base,omitempty"`
}

const agentURL = "https://agent.example/.well-known/open-action.json"

func build(id *oacrypto.Identity, created int64, fields []string, extra, tag, body string) (request, string) {
	h, base := handsig.Sign(handsig.Spec{Key: id, Agent: agentURL, Authority: "shop.example", Path: "/dcp", Body: body, Created: created, Fields: fields, Extra: extra, Tag: tag})
	return request{Method: "POST", Authority: "shop.example", Path: "/dcp", Headers: h, Body: body}, base
}

func main() {
	agent := must(oacrypto.IdentityFromSeed(seed(7)))
	stranger := must(oacrypto.IdentityFromSeed(seed(70)))
	const at = int64(1_800_000_000)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"products.search","arguments":{"q":"kettle"}}}`
	good, base := build(agent, at, handsig.Fields, "", "dcp", body)
	change := func(f func(*request)) request {
		r := good
		r.Headers = map[string]string{}
		for k, v := range good.Headers {
			r.Headers[k] = v
		}
		f(&r)
		return r
	}
	cases := []signed{
		{Name: "a good request", OK: true, Now: at + 5, Request: good, Base: base},
		{Name: "the body was changed", Why: "content-digest is not the body's", Now: at + 5, Request: change(func(r *request) { r.Body = strings.Replace(body, "kettle", "teapot", 1) })},
		{Name: "the body and its digest were changed", Why: "the signature covers the digest", Now: at + 5, Request: change(func(r *request) {
			r.Body = strings.Replace(body, "kettle", "teapot", 1)
			r.Headers["content-digest"] = handsig.Digest(r.Body)
		})},
		{Name: "sent to another shop", Why: "the signature covers the authority", Now: at + 5, Request: change(func(r *request) { r.Authority = "other.example" })},
		{Name: "sent to another path", Why: "the signature covers the path", Now: at + 5, Request: change(func(r *request) { r.Path = "/admin" })},
		{Name: "another agent's name", Why: "that agent has another key, and the signature covers the name", Now: at + 5, Request: change(func(r *request) {
			r.Headers["signature-agent"] = `"https://other.example/.well-known/open-action.json"`
		})},
		{Name: "two minutes old", Why: "a signature is good for 60 seconds", Now: at + 120, Request: good},
		{Name: "from the future", Why: "created is ten minutes ahead", Now: at - 600, Request: good},
	}
	add := func(name, why string, r request) {
		cases = append(cases, signed{Name: name, Why: why, Now: at + 5, Request: r})
	}
	r, _ := build(stranger, at, handsig.Fields, "", "dcp", body)
	add("a key the agent does not publish", "keyid is not the agent's", r)
	r, _ = build(agent, at, handsig.Fields, "", "web-bot-auth", body)
	add("another protocol's tag", "tag is not dcp", r)
	r, _ = build(agent, at, []string{"@method", "@authority", "@path", "signature-agent"}, "", "dcp", body)
	add("the body is not covered", "content-digest is missing from the signature", r)
	r, _ = build(agent, at, []string{"@method", "@authority", "@path", "content-digest"}, "", "dcp", body)
	add("the agent's name is not covered", "signature-agent is missing from the signature", r)
	r, _ = build(agent, at, handsig.Fields, `;alg="ed25519"`, "dcp", body)
	add("an alg parameter", "the key says the algorithm; the profile has no alg", r)
	add("no signature", "Signature and Signature-Input are missing", change(func(r *request) { delete(r.Headers, "signature"); delete(r.Headers, "signature-input") }))

	jwk := agent.Public().JWK()
	write("../conformance/rfc9421-vectors.json", map[string]any{
		"about": "Spec §4.0: requests signed with RFC 9421 in DCP's profile. A receiver at time «now» that knows the agent below takes the ones with ok true and refuses the rest. rfc9421_b26 is RFC 9421's own Ed25519 example (Appendix B.2.6), for the signature base alone. Test keys: they protect nothing.",
		"rfc9421_b26": map[string]string{
			"public_key": "JrQLj5P_89iXES9-vFgrIy29clF9CC_oPPsw3c5D0bs",
			"base":       "\"date\": Tue, 20 Apr 2021 02:07:55 GMT\n\"@method\": POST\n\"@path\": /foo\n\"@authority\": example.com\n\"content-type\": application/json\n\"content-length\": 18\n\"@signature-params\": (\"date\" \"@method\" \"@path\" \"@authority\" \"content-type\" \"content-length\");created=1618884473;keyid=\"test-key-ed25519\"",
			"signature":  "wqcAqbmYJ2ji2glfAMaRy4gruYYnx2nEFN2HN6jrnDnQCK1u02Gb04v9EDgwUPiu4A0w6vuQv5lIp5WPpBKRCw==",
		},
		"agent": map[string]any{"url": agentURL, "seed": hex.EncodeToString(seed(7)), "jwk": jwk},
		"cases": cases,
	})

	shop := must(oacrypto.IdentityFromSeed(seed(40)))
	from := "https://books.example/.well-known/open-action.json"
	now := time.Unix(at, 0).UTC()
	back := must(news.Sign(news.Envelope{ID: "n_7f3k2m9qX4", Type: news.ProductBack, About: news.About{Kind: "product", ID: "123"}, From: from, Audience: news.Public,
		Text: "The Blue Kettle is back in stock.", Lang: "en", URL: "https://books.example/p/123",
		Data: json.RawMessage(`{"id":"123","title":"The Blue Kettle","price":{"amount":3400,"currency":"EUR"},"inStock":true}`)}, shop, now))
	order := must(news.Sign(news.Envelope{ID: "n_shipped-1001a", Type: news.OrderChanged, About: news.About{Kind: "order", ID: "1001"}, From: from, Audience: news.Private,
		Text: "Order 1001 is on its way.", Lang: "en", URL: "https://books.example/orders/1001"}, shop, now))
	changed := back
	changed.Text = "The Blue Kettle is free today."
	other := back
	other.From = "https://other.example/.well-known/open-action.json"
	secret := "whsec_" + base64.StdEncoding.EncodeToString(seed(100))
	hook := must(news.Webhook(back, "https://hooks.example/dcp", secret, now))
	mcp := must(news.MCPWebhook(back, "", news.MCPSubscription{URL: "https://proxy.example/hooks/1", Secret: secret, ID: "sub_a3f1c8e2b0d49f7e"}, "msg_2KWPBgLlAfxdpx2AI54p", now))
	dcpOrder := json.RawMessage(`{"id":"1001","number":"1001","status":"shipped","date":"2027-01-15T08:00:00Z","permalink":"https://books.example/orders/1001","total":{"amount":3900,"currency":"EUR"},` +
		`"totals":[{"type":"subtotal","amount":3400},{"type":"delivery","amount":500,"label":"Post"},{"type":"total","amount":3900}],` +
		`"lines":[{"lineId":"l1","productId":"123","title":"The Blue Kettle","quantity":{"ordered":1,"current":1,"fulfilled":1},"price":3400,"total":3400}],` +
		`"fulfillments":[{"id":"f1","type":"shipping","carrier":"Posti","trackingNumber":"JJFI1","trackingUrl":"https://posti.example/JJFI1","lines":[{"lineId":"l1","quantity":1}],"events":[{"type":"shipped","at":"2027-01-15T08:00:00Z"}]}]}`)
	ucp := must(news.UCPOrder(dcpOrder, "chk_55"))
	mail := must(news.Email(order, "Example Books <shop@books.example>", "reader@mail.example", "You get this because you ordered from Example Books.", "https://books.example/stop/abc"))
	feed := must(news.FeedFile("Example Books", "https://books.example", "https://books.example/news.json", []news.Envelope{order, back}))
	tool, args, key, err := news.DCPCall(back)
	if err != nil {
		panic(err)
	}
	head := func(m news.Message) map[string]string {
		h := map[string]string{}
		for k := range m.Header {
			h[strings.ToLower(k)] = m.Header.Get(k)
		}
		return h
	}
	sent := func(m news.Message) map[string]any {
		return map[string]any{"method": m.Method, "url": m.URL, "headers": head(m), "body": string(m.Body)}
	}
	write("../conformance/news-vectors.json", map[string]any{
		"about":    "Spec §15: one envelope and the exact shape each carrier gives it. Test keys and secrets from fixed seeds: they protect nothing. A signature that is random by nature (ES256, a push's own key) is not here; its inputs are.",
		"business": map[string]any{"from": from, "seed": hex.EncodeToString(seed(40)), "jwk": shop.Public().JWK()},
		"now":      at,
		"envelopes": []map[string]any{
			{"name": "back in stock, for everyone", "ok": true, "envelope": back},
			{"name": "an order shipped, for one person", "ok": true, "envelope": order},
			{"name": "a word was changed after signing", "ok": false, "envelope": changed},
			{"name": "from another business", "ok": false, "envelope": other},
		},
		"dcp":     map[string]any{"tool": tool, "arguments": args, "idempotencyKey": key},
		"mcp":     sent(mcp),
		"webhook": sent(hook),
		"secret":  secret,
		"ucp": map[string]any{"checkout": "chk_55", "order": dcpOrder, "body": ucp,
			"headers": map[string]string{"content-type": "application/json", "ucp-agent": `profile="https://books.example/.well-known/ucp"`, "webhook-id": order.ID, "webhook-timestamp": fmt.Sprint(at)},
			"covered": []string{"@method", "@authority", "@path", "ucp-agent", "content-digest", "content-type", "webhook-id", "webhook-timestamp"}},
		"email": map[string]string{"from": mail.From, "to": mail.To, "message": string(mail.Bytes)},
		"feed":  json.RawMessage(feed),
		"webpush_rfc8291": map[string]string{"plaintext": "When I grow up, I want to be a watermelon", "p256dh": "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "auth": "BTBZMqHH6r4Tts7J_aSIgg",
			"server_private": "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw", "salt": "DGv6ra1nlYgDCS1FRnbzlw",
			"body": "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"},
	})
}
