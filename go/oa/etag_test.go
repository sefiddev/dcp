package oa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The hourly refresh of a store's document costs a 304, not the 9 kB document again (decision 0251). Fails before the
// change: the server sent no ETag and the client never asked.
func TestDiscoveryETag(t *testing.T) {
	w := newWorld(t, true, true, "required")
	// the server's side: a tag, then 304 for it, for a list holding it and for «*», and 200 for another
	rec := httptest.NewRecorder()
	w.srv.ServeDiscovery(rec, httptest.NewRequest(http.MethodGet, WellKnown, nil))
	tag := rec.Header().Get("ETag")
	if rec.Code != 200 || tag == "" || rec.Body.Len() < 1000 {
		t.Fatalf("first: %d %q %d bytes", rec.Code, tag, rec.Body.Len())
	}
	for _, inm := range []string{tag, `"x", ` + tag, "W/" + tag, "*"} {
		r := httptest.NewRequest(http.MethodGet, WellKnown, nil)
		r.Header.Set("If-None-Match", inm)
		rec := httptest.NewRecorder()
		w.srv.ServeDiscovery(rec, r)
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Fatalf("If-None-Match %s: %d, %d bytes", inm, rec.Code, rec.Body.Len())
		}
	}
	r := httptest.NewRequest(http.MethodGet, WellKnown, nil)
	r.Header.Set("If-None-Match", `"other"`)
	rec = httptest.NewRecorder()
	w.srv.ServeDiscovery(rec, r)
	if rec.Code != 200 {
		t.Fatalf("other tag: %d", rec.Code)
	}
	// the client's side: an hour later it asks with the tag, gets 304, keeps the verified document and its sessions
	if w.site.ETag != tag {
		t.Fatalf("client kept %q, want %q", w.site.ETag, tag)
	}
	var got []int
	w.client.HTTP = &http.Client{Transport: roundTripFunc(func(q *http.Request) (*http.Response, error) {
		resp, err := http.DefaultTransport.RoundTrip(q)
		if err == nil && q.Method == http.MethodGet {
			got = append(got, resp.StatusCode)
		}
		return resp, err
	})}
	later := time.Now().Add(61 * time.Minute)
	w.client.Now = func() time.Time { return later }
	s, err := w.client.Discover(context.Background(), w.site.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != http.StatusNotModified || s.Doc.Sig != w.site.Doc.Sig || !s.Fetched.Equal(later) {
		t.Fatalf("refresh: statuses %v, same doc %v, fetched %v", got, s.Doc.Sig == w.site.Doc.Sig, s.Fetched)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }
