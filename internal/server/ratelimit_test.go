package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// TestRateLimitRejectsBurst is a regression test for a pen-test finding: no
// endpoint had any rate limiting, so a single caller could hammer the API
// (and everything behind it — the admin socket, disk writes) without bound.
func TestRateLimitRejectsBurst(t *testing.T) {
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  t.TempDir() + "/none.sock",
		YggdrasilConfig:  t.TempDir() + "/none.conf",
		BackendVersion:   "test",
		ListenAddr:       ":0",
		RateLimitRPS:     1,
		RateLimitBurst:   3,
	}
	ts := httptest.NewServer(server.New(cfg))
	t.Cleanup(ts.Close)

	var got200, got429 int
	for i := 0; i < 10; i++ {
		resp, err := http.Get(ts.URL + "/api/status")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			got200++
		case http.StatusTooManyRequests:
			got429++
		default:
			t.Errorf("unexpected status %d", resp.StatusCode)
		}
	}
	if got429 == 0 {
		t.Errorf("expected at least one 429 out of 10 rapid requests (burst=3), got 0")
	}
	if got200 == 0 {
		t.Errorf("expected at least one 200 (burst should allow some through), got 0")
	}
	t.Logf("200s=%d 429s=%d", got200, got429)
}

// TestRateLimitDisabledByDefault confirms a zero-value config (as every
// existing test in this package constructs) leaves rate limiting off, so it
// never introduces flakiness into unrelated tests.
func TestRateLimitDisabledByDefault(t *testing.T) {
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  t.TempDir() + "/none.sock",
		YggdrasilConfig:  t.TempDir() + "/none.conf",
		BackendVersion:   "test",
		ListenAddr:       ":0",
	}
	ts := httptest.NewServer(server.New(cfg))
	t.Cleanup(ts.Close)

	for i := 0; i < 20; i++ {
		resp, err := http.Get(ts.URL + "/api/status")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200 (rate limiting should be off)", i, resp.StatusCode)
		}
	}
}
