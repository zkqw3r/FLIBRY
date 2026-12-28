package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProtect(t *testing.T) {
	handler := protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		origin     string
		size, want int
	}{
		{"https://app.example", 10, 204},
		{"https://other.example", 10, 403},
		{"https://app.example", 16385, 413},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://app.example/login", strings.NewReader(strings.Repeat("x", tc.size)))
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: %d", tc.origin, rec.Code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") == "" {
			t.Error("missing headers")
		}
	}
}
