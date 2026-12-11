package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// MaxBody is the largest request the bridge reads.
const MaxBody = 64 << 10

// Handler serves UCP, ACP (when ACPToken is set), plain MCP and the buyer's continue page, at paths relative to
// Base (mount it with http.StripPrefix).
//
//	/                                              every door of this store, in one answer
//	/.well-known/ucp                               UCP business profile (REST, MCP and A2A transports)
//	/ucp/mcp                                       UCP over MCP (its OpenRPC tool names)
//	/.well-known/agent-card.json, /a2a             UCP over A2A (Agent Card, message/send with DataParts)
//	/ucp/v1/catalog/{search,lookup,product}        UCP catalog
//	/ucp/v1/checkout-sessions[/{id}[/complete|/cancel]]
//	/checkout_sessions[/{id}[/complete|/cancel]]   ACP, with its bearer token
//	/mcp                                           plain MCP (Streamable HTTP)
//	/continue/{id}                                 the buyer signs in with the store's code and goes to its pay link
func (b *Bridge) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", b.index)
	m.HandleFunc("GET /.well-known/ucp", b.ucpProfile)
	m.HandleFunc("POST /ucp/mcp", b.ucpMCP)
	m.HandleFunc("GET /.well-known/agent-card.json", b.a2aCard)
	m.HandleFunc("POST /a2a", b.a2a)
	m.HandleFunc("POST /ucp/v1/catalog/search", b.ucpSearch)
	m.HandleFunc("POST /ucp/v1/catalog/lookup", b.ucpLookup)
	m.HandleFunc("POST /ucp/v1/catalog/product", b.ucpProduct)
	m.HandleFunc("POST /ucp/v1/checkout-sessions", b.idem(b.ucpCreate))
	m.HandleFunc("GET /ucp/v1/checkout-sessions/{id}", b.ucpGet)
	m.HandleFunc("PUT /ucp/v1/checkout-sessions/{id}", b.idem(b.ucpUpdate))
	m.HandleFunc("POST /ucp/v1/checkout-sessions/{id}/complete", b.idem(b.ucpComplete))
	m.HandleFunc("POST /ucp/v1/checkout-sessions/{id}/cancel", b.idem(b.ucpCancel))
	m.HandleFunc("POST /checkout_sessions", b.acpAuth(b.idem(b.acpCreate)))
	m.HandleFunc("GET /checkout_sessions/{id}", b.acpAuth(b.acpGet))
	m.HandleFunc("POST /checkout_sessions/{id}", b.acpAuth(b.idem(b.acpUpdate)))
	m.HandleFunc("POST /checkout_sessions/{id}/complete", b.acpAuth(b.idem(b.acpComplete)))
	m.HandleFunc("POST /checkout_sessions/{id}/cancel", b.acpAuth(b.idem(b.acpCancel)))
	m.Handle("/mcp", b.mcpHandler())
	m.HandleFunc("GET /continue/{id}", b.page)
	m.HandleFunc("POST /continue/{id}", b.page)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		m.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

// idem keeps a write's answer by its Idempotency-Key for a day (UCP and ACP both require the key on writes): the
// same key and body gives the same answer, the same key with another body is 409.
type idemEntry struct {
	sum    [32]byte
	status int
	body   []byte
	at     time.Time
}

var (
	idemMu sync.Mutex
	idemM  = map[string]idemEntry{}
)

func (b *Bridge) idem(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" || len(key) > 255 {
			h(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "too large"})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		k := b.Base + " " + r.Method + " " + r.URL.Path + " " + key
		sum := sha256.Sum256(body)
		idemMu.Lock()
		e, seen := idemM[k]
		if seen && time.Since(e.at) > 24*time.Hour {
			seen = false
		}
		idemMu.Unlock()
		if seen {
			if e.sum != sum {
				writeJSON(w, http.StatusConflict, map[string]any{"error": "idempotency_key_reused", "message": "This Idempotency-Key was used with another body."})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotency-Key", key)
			w.WriteHeader(e.status)
			_, _ = w.Write(e.body)
			return
		}
		rec := &recorder{ResponseWriter: w, status: 200}
		w.Header().Set("Idempotency-Key", key)
		h(rec, r)
		if rec.status < 500 {
			idemMu.Lock()
			if len(idemM) > 100_000 { // a cap, not a cache policy: drop what is older than a day
				for kk, v := range idemM {
					if time.Since(v.at) > 24*time.Hour {
						delete(idemM, kk)
					}
				}
			}
			idemM[k] = idemEntry{sum: sum, status: rec.status, body: rec.buf.Bytes(), at: time.Now()}
			idemMu.Unlock()
		}
	}
}

type recorder struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (r *recorder) WriteHeader(s int) { r.status = s; r.ResponseWriter.WriteHeader(s) }
func (r *recorder) Write(p []byte) (int, error) {
	r.buf.Write(p)
	return r.ResponseWriter.Write(p)
}

// storeOrigin is the store's home page, from its discovery URL.
func (b *Bridge) storeOrigin() string {
	if i := strings.Index(b.Store, "/.well-known/"); i > 0 {
		return b.Store[:i] + "/"
	}
	return b.Store
}
