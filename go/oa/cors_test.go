package oa

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// bugs 152 and 153: an allowed origin gets a preflight and readable answers; another gets 403 and no CORS
func TestCORS(t *testing.T) {
	s := &Server{AllowOrigins: []string{"https://app.example"}}
	q := httptest.NewRequest(http.MethodOptions, "/oa", nil)
	q.Header.Set("Origin", "https://app.example")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, q)
	h := rec.Header()
	if rec.Code != 204 || h.Get("Access-Control-Allow-Origin") != "https://app.example" || !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Signature-Input") {
		t.Fatalf("preflight: %d %v", rec.Code, h)
	}
	q = httptest.NewRequest(http.MethodPost, "/oa", strings.NewReader("{}"))
	q.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, q)
	if rec.Code != 403 || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("other origin: %d %v", rec.Code, rec.Header())
	}
}
