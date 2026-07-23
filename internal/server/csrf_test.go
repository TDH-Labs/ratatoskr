package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestCSRFBlocksSimpleRequest is the regression test for the drive-by hole:
// requireAdmin trusts loopback with no token, so a hostile page the operator
// visits could POST to http://127.0.0.1:8080 with a CORS-safelisted content
// type — which needs no preflight, so the request (and its side effect) lands
// even though CORS blocks reading the response. Requiring application/json
// forces a preflight that same-origin CORS then refuses.
func TestCSRFBlocksSimpleRequest(t *testing.T) {
	srv := contractServer(t, "")

	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data", ""} {
		req := httptest.NewRequest("POST", "/api/client-exit",
			strings.NewReader(`{"enabled":true,"address":"200:dead::1","prefix":"::/0"}`))
		req.RemoteAddr = "127.0.0.1:5555" // the trusted-by-default loopback path
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("POST with Content-Type %q: want 415, got %d (%s)", ct, rec.Code, rec.Body.String())
		}
	}
}

// TestCSRFBlocksCrossSiteFetchMetadata covers the defense-in-depth layer: a
// browser that sends Sec-Fetch-Site gets rejected on a cross-site state change
// even if it somehow supplies a JSON content type.
func TestCSRFBlocksCrossSiteFetchMetadata(t *testing.T) {
	srv := contractServer(t, "")

	for _, site := range []string{"cross-site", "same-site"} {
		req := httptest.NewRequest("POST", "/api/exit-node", strings.NewReader(`{"enabled":true}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", site)
		req.RemoteAddr = "127.0.0.1:5555"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("Sec-Fetch-Site %q: want 403, got %d (%s)", site, rec.Code, rec.Body.String())
		}
	}
}

// TestCSRFAllowsLegitimateRequests confirms the guard doesn't break real
// clients: same-origin JSON writes pass, reads are never blocked, and a
// token-bearing cross-site request (the opt-in remote-control flow, where the
// bearer is a non-ambient credential) is exempt from the Sec-Fetch-Site check.
func TestCSRFAllowsLegitimateRequests(t *testing.T) {
	srv := contractServer(t, "")

	req := httptest.NewRequest("POST", "/api/exit-node", strings.NewReader(`{"enabled":false}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnsupportedMediaType || rec.Code == http.StatusForbidden {
		t.Errorf("same-origin JSON write was blocked: %d (%s)", rec.Code, rec.Body.String())
	}

	// A read with no content type at all must still work.
	req = httptest.NewRequest("GET", "/api/status", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/status: want 200, got %d", rec.Code)
	}

	// Cross-site + bearer token: not CSRF-exposed, so it must reach auth
	// (401 for a bogus token) rather than being refused as cross-site.
	req = httptest.NewRequest("POST", "/api/exit-node", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Authorization", "Bearer rk_nope")
	req.RemoteAddr = "[200:1234::5]:5555"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("cross-site w/ bearer: want 401 from auth, got %d (%s)", rec.Code, rec.Body.String())
	}
}
