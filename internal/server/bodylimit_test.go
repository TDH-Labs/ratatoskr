package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// TestBodyOverLimitRejected is a regression test for a pen-test finding: no
// inbound request had a size cap, so a handler's json.Decode would happily
// buffer an arbitrarily large body. With MaxBodyBytes set, an oversized body
// must be rejected rather than accepted.
func TestBodyOverLimitRejected(t *testing.T) {
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  t.TempDir() + "/none.sock",
		YggdrasilConfig:  t.TempDir() + "/none.conf",
		BackendVersion:   "test",
		ListenAddr:       ":0",
		MaxBodyBytes:     1024,
	}
	ts := httptest.NewServer(server.New(cfg))
	t.Cleanup(ts.Close)

	oversized := `{"uri":"` + strings.Repeat("a", 2000) + `"}`
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/peers", strings.NewReader(oversized))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// The oversized body must not be accepted as a valid peer add. The
	// handler observes MaxBytesReader's error as a decode failure, which
	// peerURIFromBody treats as an empty "uri" -> 400 "Missing uri".
	if resp.StatusCode == http.StatusOK {
		t.Errorf("oversized body was accepted (status 200), want rejection")
	}
}

// TestBodyWithinLimitAccepted confirms the cap doesn't reject normal-sized
// requests.
func TestBodyWithinLimitAccepted(t *testing.T) {
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  t.TempDir() + "/none.sock",
		YggdrasilConfig:  t.TempDir() + "/none.conf",
		BackendVersion:   "test",
		ListenAddr:       ":0",
		MaxBodyBytes:     1024,
	}
	ts := httptest.NewServer(server.New(cfg))
	t.Cleanup(ts.Close)

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}
