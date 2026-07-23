package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestJoinListenerServesOnlyJoinRequest pins the security property the second
// listener exists for. The membership firewall now opens THIS port to the whole
// mesh (and no longer opens the management port at all), so anything that leaks
// onto this mux is reachable by a non-member — including a revoked device.
// Every other route must 404 here regardless of method.
func TestJoinListenerServesOnlyJoinRequest(t *testing.T) {
	srv := contractServer(t, "")
	join := srv.JoinHandler()

	mustNotServe := []struct{ method, path string }{
		{"GET", "/api/status"},
		{"GET", "/api/self"},
		{"GET", "/api/peers"},
		{"POST", "/api/peers"},
		{"GET", "/api/network"},
		{"GET", "/api/network/roster"},
		{"POST", "/api/network/create"},
		{"POST", "/api/network/approve"},
		{"POST", "/api/exit-node"},
		{"POST", "/api/client-exit"},
		{"GET", "/api/devices"},
		{"POST", "/api/admin/devices"},
		{"GET", "/api/network/export-key"},
		{"GET", "/"}, // not even the static frontend
	}
	for _, c := range mustNotServe {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "[200:2222::2]:5555" // a mesh caller, as in production
		rec := httptest.NewRecorder()
		join.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s on the join listener: want 404, got %d — this surface is mesh-reachable by non-members",
				c.method, c.path, rec.Code)
		}
	}
}

// TestJoinListenerAcceptsJoinRequest confirms the one route it does serve is
// actually reachable there (and still runs the shared middleware — a non-JSON
// content type is refused by the CSRF guard, not silently accepted).
func TestJoinListenerAcceptsJoinRequest(t *testing.T) {
	srv := contractServer(t, "")
	join := srv.JoinHandler()

	body := `{"name":"p","ygg_address":"200:2222::2","node_key":"k"}`

	req := httptest.NewRequest("POST", "/api/network/join-request", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "[200:2222::2]:5555"
	rec := httptest.NewRecorder()
	join.ServeHTTP(rec, req)
	// No network exists on this node, so the handler returns 400 — the point is
	// that it REACHED the handler (not 404/405).
	if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
		t.Fatalf("join-request not served on the join listener: %d (%s)", rec.Code, rec.Body.String())
	}

	// The shared middleware chain must still apply here.
	req = httptest.NewRequest("POST", "/api/network/join-request", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/plain")
	req.RemoteAddr = "[200:2222::2]:5555"
	rec = httptest.NewRecorder()
	join.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("join listener should enforce the JSON content type: want 415, got %d", rec.Code)
	}
}
