package oa

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/open-action-protocol/go/oacrypto"
)

// The budget of spec §8.3, measured.
func TestBudget(t *testing.T) {
	w := newWorld(t, true, true, "preferred")
	ctx := context.Background()

	// the handshake: one request and one answer per pair per day
	agent, _ := oacrypto.NewIdentity(true)
	_, kem, _ := w.site.Doc.KEMKey(true)
	p, _ := oacrypto.OpenSession(agent, "https://agent.example", "k1", kem, true, time.Now())
	open, _ := json.Marshal(p.Request())
	t.Logf("handshake request: %d bytes (hybrid)", len(open))

	// a changes page of 1,000 ids
	f := &MemoryFeed{}
	for i := 0; i < 1000; i++ {
		f.Put(fmt.Sprintf("product:%d", 100000+i), fmt.Sprintf("v%d", 1000+i), "upsert")
	}
	page, _ := f.Changes(ctx, "", 1000)
	pb, _ := json.Marshal(page)
	t.Logf("changes page of 1,000 ids: %d bytes", len(pb))
	if len(pb) > 64<<10 {
		t.Fatalf("changes page %d bytes, budget 64 KB", len(pb))
	}

	// an unchanged re-check, as it travels (sealed body)
	var size int
	w.srv.Knowledge = kb{version: "v3"}
	probe := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		w.srv.ServeHTTP(rec, r)
		size = rec.Body.Len()
		for k, v := range rec.Header() {
			rw.Header()[k] = v
		}
		rw.WriteHeader(rec.Code)
		_, _ = rw.Write(rec.Body.Bytes())
	}))
	defer probe.Close()
	w.site.Endpoint.Host = strings.TrimPrefix(probe.URL, "http://")
	if _, err := w.client.Read(ctx, w.site, "kb://shipping", "v3"); err != nil {
		t.Fatal(err)
	}
	t.Logf("unchanged re-check answer: %d bytes sealed", size)
	if size > 150 {
		t.Fatalf("re-check %d bytes, budget 150", size)
	}
}

// Calls per second and p95 of one sealed tool call over HTTP on this machine (no network in between).
func TestCallSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	w := newWorld(t, true, true, "preferred")
	ctx := context.Background()
	if _, err := w.client.Call(ctx, w.site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Guest: "g"}); err != nil {
		t.Fatal(err)
	}
	const n = 2000
	ds := make([]time.Duration, 0, n)
	t0 := time.Now()
	for i := 0; i < n; i++ {
		s := time.Now()
		if _, err := w.client.Call(ctx, w.site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Guest: "g"}); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, time.Since(s))
	}
	all := time.Since(t0)
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	t.Logf("sealed calls: %d in %v, %.0f a second, p50 %v, p95 %v, p99 %v", n, all.Round(time.Millisecond), n/all.Seconds(), ds[n/2], ds[n*95/100], ds[n*99/100])
	// with an identity: the agent signs a hybrid identity per call
	me := &Claims{Phone: "+989120000000"}
	ds = ds[:0]
	t0 = time.Now()
	for i := 0; i < 300; i++ {
		s := time.Now()
		if _, err := w.client.Call(ctx, w.site, "cart.add", map[string]int{"quantity": 1}, CallOptions{Identity: me}); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, time.Since(s))
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	t.Logf("sealed calls with a signed-in person: 300, p50 %v, p95 %v", ds[150], ds[285])
}

func BenchmarkHandshake(b *testing.B) {
	agent, _ := oacrypto.NewIdentity(true)
	biz, _ := oacrypto.NewIdentity(true)
	kem, _ := oacrypto.NewKEMKey(true)
	now := time.Now()
	for b.Loop() {
		p, _ := oacrypto.OpenSession(agent, "a", "k", kem.Public(), true, now)
		_, ans, err := oacrypto.AcceptSession(biz, kem, p.Request(), agent.Public(), true, now)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := p.Finish(ans, biz.Public(), now); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSealOpen1KB(b *testing.B) {
	agent, _ := oacrypto.NewIdentity(false)
	biz, _ := oacrypto.NewIdentity(false)
	kem, _ := oacrypto.NewKEMKey(true)
	now := time.Now()
	p, _ := oacrypto.OpenSession(agent, "a", "k", kem.Public(), true, now)
	bs, ans, _ := oacrypto.AcceptSession(biz, kem, p.Request(), agent.Public(), false, now)
	as, _ := p.Finish(ans, biz.Public(), now)
	msg := []byte(strings.Repeat("x", 1024))
	b.SetBytes(1024)
	for b.Loop() {
		m, _ := as.Seal("POST", "/oa", msg, now)
		if _, err := bs.Open("POST", "/oa", m, nil, now); err != nil {
			b.Fatal(err)
		}
	}
}
