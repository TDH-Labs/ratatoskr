package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doIPv4Request(t *testing.T, srv http.Handler, method, path, body, remoteAddr string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestIPv4PolicyStatusShape(t *testing.T) {
	srv := contractServer(t, "")
	status, body := doIPv4Request(t, srv, "GET", "/api/ipv4-policy", "", "127.0.0.1:5555")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	gw, ok := body["gateway"].(map[string]any)
	if !ok {
		t.Fatalf("gateway = %v, want an object", body["gateway"])
	}
	for _, k := range []string{"authorized", "blocked", "forwarding"} {
		if _, ok := gw[k]; !ok {
			t.Errorf("gateway missing key %q", k)
		}
	}
	client, ok := body["client"].(map[string]any)
	if !ok {
		t.Fatalf("client = %v, want an object", body["client"])
	}
	for _, k := range []string{"authorized", "blocked", "allowlisted_peers", "unresolved_peer_hosts"} {
		if _, ok := client[k]; !ok {
			t.Errorf("client missing key %q", k)
		}
	}
}

func TestIPv4PolicyDefaultsBlocked(t *testing.T) {
	srv := contractServer(t, "")
	_, body := doIPv4Request(t, srv, "GET", "/api/ipv4-policy", "", "127.0.0.1:5555")
	gw := body["gateway"].(map[string]any)
	client := body["client"].(map[string]any)
	if gw["authorized"] != false {
		t.Errorf("gateway.authorized default = %v, want false", gw["authorized"])
	}
	if client["authorized"] != false {
		t.Errorf("client.authorized default = %v, want false", client["authorized"])
	}
}

func TestIPv4GatewayAuthSetTogglesAndReports(t *testing.T) {
	srv := contractServer(t, "")
	status, body := doIPv4Request(t, srv, "POST", "/api/ipv4-policy/gateway", `{"authorized":true}`, "127.0.0.1:5555")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	if body["status"] != "ipv4_gateway_policy_updated" {
		t.Errorf("status = %v", body["status"])
	}
	if body["authorized"] != true {
		t.Errorf("authorized = %v, want true", body["authorized"])
	}

	// Reflected on the combined status endpoint too.
	_, statusBody := doIPv4Request(t, srv, "GET", "/api/ipv4-policy", "", "127.0.0.1:5555")
	gw := statusBody["gateway"].(map[string]any)
	if gw["authorized"] != true {
		t.Errorf("gateway.authorized after toggle = %v, want true", gw["authorized"])
	}
}

func TestIPv4ClientAuthSetTogglesAndReports(t *testing.T) {
	srv := contractServer(t, "")
	status, body := doIPv4Request(t, srv, "POST", "/api/ipv4-policy/client", `{"authorized":true}`, "127.0.0.1:5555")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	if body["status"] != "ipv4_client_policy_updated" {
		t.Errorf("status = %v", body["status"])
	}
	if body["authorized"] != true {
		t.Errorf("authorized = %v, want true", body["authorized"])
	}
}

// The new endpoints are security-posture toggles, so — unlike the currently
// ungated /api/exit-node and /api/client-exit — they must be requireAdmin
// gated: a non-mesh LAN caller with no token gets 403.
func TestIPv4PolicyGuarded(t *testing.T) {
	srv := contractServer(t, "")
	guarded := []struct{ method, path string }{
		{"GET", "/api/ipv4-policy"},
		{"POST", "/api/ipv4-policy/gateway"},
		{"POST", "/api/ipv4-policy/client"},
	}
	for _, g := range guarded {
		status, _ := doIPv4Request(t, srv, g.method, g.path, "{}", "192.168.1.50:5555")
		if status != http.StatusForbidden {
			t.Errorf("%s %s from LAN: want 403, got %d", g.method, g.path, status)
		}
	}
}
