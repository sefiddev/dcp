package oa

import (
	"bytes"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// countingClient counts the POSTs it sends.
func countingClient(n *atomic.Int64) *http.Client {
	return &http.Client{Transport: rt(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			n.Add(1)
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
}

// recordingClient keeps the body of the first POST it sends.
func recordingClient(kept *[]byte) *http.Client {
	return &http.Client{Transport: rt(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && *kept == nil {
			b, _ := io.ReadAll(r.Body)
			*kept = b
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
}

func postRaw(t *testing.T, url string, body []byte) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
