package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

func serverWithCORS(t *testing.T, corsOrigins string) *httptest.Server {
	t.Helper()
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  "/nonexistent",
		CORSOrigins:      corsOrigins,
		BackendVersion:   "test",
		ListenAddr:       ":0",
	}
	ts := httptest.NewServer(server.New(cfg))
	t.Cleanup(ts.Close)
	return ts
}

func TestCORSWildcardAllowsAnyOrigin(t *testing.T) {
	ts := serverWithCORS(t, "*")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want \"*\"", got)
	}
}

func TestCORSDefaultIsSameOriginOnly(t *testing.T) {
	// Zero-value CORSOrigins ("") is config.Load's default: wildcard is opt-in
	// via RATATOSKR_CORS_ORIGINS=*, not the default, since the routes this
	// protects include ones with no auth token to fall back on.
	ts := serverWithCORS(t, "")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	req.Header.Set("Origin", "https://anything.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want no header (cross-origin fails closed)", got)
	}
}

func TestCORSAllowlistRejectsUnknownOrigin(t *testing.T) {
	ts := serverWithCORS(t, "https://trusted.example, https://also-trusted.example")

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	req.Header.Set("Origin", "https://trusted.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://trusted.example" {
		t.Errorf("allowed origin: Access-Control-Allow-Origin = %q", got)
	}

	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	req2.Header.Set("Origin", "https://not-listed.example")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if got := resp2.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unlisted origin should get no CORS header, got %q", got)
	}
}

func TestCORSPreflightOptions(t *testing.T) {
	ts := serverWithCORS(t, "*")
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/network/create", nil)
	req.Header.Set("Origin", "https://phone.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "Authorization, Content-Type")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Headers"); got == "" {
		t.Error("preflight response missing Access-Control-Allow-Headers")
	}
}

func TestCORSDoesNotTouchStaticAssets(t *testing.T) {
	ts := serverWithCORS(t, "*")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.Header.Set("Origin", "https://phone.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// Static paths are untouched by the middleware — no CORS header is set.
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("static path should not get a CORS header, got %q", got)
	}
}
