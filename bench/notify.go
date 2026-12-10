// «The store tells the agent»: each protocol's own way, sent by the store process and received by the harness, which
// plays the agent. UCP: the full order POSTed to the platform's webhook_url, RFC 9421-signed with ES256, Content-Digest,
// UCP-Agent, Webhook-Id and Webhook-Timestamp (ucp.dev …/shopping/order/). ACP: the order event POSTed to
// /agentic_checkout/webhooks/order_events with Merchant-Signature t=…,v1=HMAC-SHA256(secret, t.body)
// (openapi.agentic_checkout_webhook.yaml). DCP: the store calls the agent's orders.update tool, sealed (spec §3.1).
// MCP has no store-to-agent message outside an open session: «not in the spec».
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

type notifier struct {
	st        *Store
	hc        *http.Client
	agent     string // the harness's origin
	ucpKey    any
	dcpClient *oa.Client
	dcpSite   *oa.Site
}

func (n *notifier) ucp(ctx context.Context, o *Order, u *ucpServer) error {
	body, _ := json.Marshal(u.orderJSON(o))
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, n.agent+"/webhooks/ucp/orders", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("UCP-Agent", `profile="`+u.origin+`/.well-known/ucp"`)
	r.Header.Set("Webhook-Id", fmt.Sprintf("evt_%d", time.Now().UnixNano()))
	r.Header.Set("Webhook-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	if err := SignRequest(r, body, es256("ucp-business"), "merchant-bench"); err != nil {
		return err
	}
	return n.send(r)
}

func (n *notifier) acp(ctx context.Context, o *Order, a *acpServer) error {
	c, _ := n.st.GetCheckout(o.CheckoutID)
	body, _ := json.Marshal(map[string]any{"type": "order_update", "data": map[string]any{"type": "order", "checkout_session_id": c.ID, "permalink_url": a.origin + "/orders/" + o.ID, "status": o.Status}})
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, n.agent+"/agentic_checkout/webhooks/order_events", bytes.NewReader(body))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	m := hmac.New(sha256.New, []byte(acpWebhookSecret))
	m.Write([]byte(ts + "." + string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Merchant-Signature", "t="+ts+",v1="+hex.EncodeToString(m.Sum(nil)))
	return n.send(r)
}

func (n *notifier) dcp(ctx context.Context, o *Order) error {
	res, err := n.dcpClient.Call(ctx, n.dcpSite, "orders.update", o, oa.CallOptions{})
	if err != nil {
		return err
	}
	if res.StructuredContent == nil || res.StructuredContent.Status != oa.StatusDone {
		return fmt.Errorf("dcp: not done")
	}
	return nil
}

func (n *notifier) send(r *http.Request) error {
	resp, err := n.hc.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("webhook answered %d", resp.StatusCode)
	}
	return nil
}
