package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSecurityHeadersOnAPIAndStatic is a regression test for a pen-test
// finding: no CSP/X-Frame-Options/etc were set anywhere, on either the API
// or the static frontend it serves (next.config.js can't set them itself
// under output: 'export' — the headers have to come from the Go backend).
func TestSecurityHeadersOnAPIAndStatic(t *testing.T) {
	srv := contractServer(t, "")

	for _, path := range []string{"/api/status", "/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = loopback
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		want := map[string]string{
			"Content-Security-Policy": "default-src 'self'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'",
			"X-Frame-Options":         "DENY",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
		}
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: header %s = %q, want %q", path, k, got, v)
			}
		}
	}
}
