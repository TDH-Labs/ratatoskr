package server_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// mockYggServer starts a UNIX-socket listener that answers admin requests from
// the given table (request name -> response payload), wrapping each in the
// native success envelope. A request not in the table gets an error-status
// envelope (exercising the 502 path). It returns the socket path. The socket
// lives under /tmp to stay under the AF_UNIX path-length limit.
func mockYggServer(t *testing.T, responses map[string]map[string]any) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ygg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	sockPath := filepath.Join(dir, "y.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var req map[string]any
				if err := json.NewDecoder(conn).Decode(&req); err != nil {
					return
				}
				name, _ := req["request"].(string)
				payload, ok := responses[name]
				if !ok {
					json.NewEncoder(conn).Encode(map[string]any{
						"status": "error", "error": "unknown request",
					})
					return
				}
				json.NewEncoder(conn).Encode(map[string]any{
					"status": "success", "response": payload,
				})
			}()
		}
	}()
	return sockPath
}

// serverWithSocket builds a test HTTP server whose admin client points at sock.
func serverWithSocket(t *testing.T, sock string) *httptest.Server {
	t.Helper()
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  sock,
		BackendVersion:   "test",
		ListenAddr:       ":0",
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return ts
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func TestSelfSuccess(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{
		"getSelf": {
			"address":         "200:1234::1",
			"key":             "testkey123",
			"subnet":          "300:1234::/64",
			"routing_entries": 7,
			"build_name":      "yggdrasil",
			"build_version":   "0.5.5",
		},
	})
	ts := serverWithSocket(t, sock)

	status, body := getJSON(t, ts.URL+"/api/self")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d", status)
	}
	want := map[string]any{
		"address":       "200:1234::1",
		"key":           "testkey123",
		"subnet":        "300:1234::/64",
		"build_name":    "yggdrasil",
		"build_version": "0.5.5",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("%s = %v, want %v", k, body[k], v)
		}
	}
	// JSON numbers decode as float64.
	if body["routing_entries"] != float64(7) {
		t.Errorf("routing_entries = %v, want 7", body["routing_entries"])
	}
	// The canonical contract drops coords entirely.
	if _, ok := body["coords"]; ok {
		t.Error("response should not contain coords")
	}
}

func TestSelfMissingFieldsDefault(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{
		"getSelf": {"address": "200:1234::1"}, // only address
	})
	ts := serverWithSocket(t, sock)

	status, body := getJSON(t, ts.URL+"/api/self")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d", status)
	}
	for _, k := range []string{"key", "subnet", "build_name", "build_version"} {
		if body[k] != "" {
			t.Errorf("%s = %v, want empty string", k, body[k])
		}
	}
	if body["routing_entries"] != float64(0) {
		t.Errorf("routing_entries = %v, want 0", body["routing_entries"])
	}
}

func TestSelfConnectionError(t *testing.T) {
	// No socket at this path → ConnError → 503.
	ts := serverWithSocket(t, "/nonexistent/yggdrasil.sock")
	status, body := getJSON(t, ts.URL+"/api/self")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", status)
	}
	if _, ok := body["error"]; !ok {
		t.Error("error field missing from 503 body")
	}
}

func TestSelfProtocolError(t *testing.T) {
	// Socket responds with an error status (request absent from table) → 502.
	sock := mockYggServer(t, map[string]map[string]any{}) // no getSelf
	ts := serverWithSocket(t, sock)
	status, body := getJSON(t, ts.URL+"/api/self")
	if status != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", status)
	}
	if _, ok := body["error"]; !ok {
		t.Error("error field missing from 502 body")
	}
}

func TestPeersSuccessNormalized(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{
		"getPeers": {
			"peers": []any{
				// Use the alternate field names to prove normalization:
				// remote→uri, ip→address, rx_bytes→bytes_recv, tx_bytes→bytes_sent.
				map[string]any{
					"remote":   "tls://198.51.100.7:9001",
					"ip":       "200:abcd::1",
					"key":      "peer1",
					"up":       true,
					"tx_bytes": 1000,
					"rx_bytes": 2000,
				},
			},
		},
	})
	ts := serverWithSocket(t, sock)

	status, body := getJSON(t, ts.URL+"/api/peers")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d", status)
	}
	peers, ok := body["peers"].([]any)
	if !ok || len(peers) != 1 {
		t.Fatalf("want 1 peer, got %v", body["peers"])
	}
	p := peers[0].(map[string]any)
	checks := map[string]any{
		"uri":        "tls://198.51.100.7:9001",
		"address":    "200:abcd::1",
		"key":        "peer1",
		"up":         true,
		"bytes_sent": float64(1000),
		"bytes_recv": float64(2000),
	}
	for k, v := range checks {
		if p[k] != v {
			t.Errorf("peer.%s = %v, want %v", k, p[k], v)
		}
	}
	// Absent fields fall back to their typed zero value.
	if p["port"] != float64(0) {
		t.Errorf("peer.port = %v, want 0", p["port"])
	}
	if p["inbound"] != false {
		t.Errorf("peer.inbound = %v, want false", p["inbound"])
	}
}

func TestPeersEmptyWhenAbsent(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{
		"getPeers": {}, // no peers field
	})
	ts := serverWithSocket(t, sock)

	status, body := getJSON(t, ts.URL+"/api/peers")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d", status)
	}
	peers, ok := body["peers"].([]any)
	if !ok {
		t.Fatalf("peers should default to a list, got %T", body["peers"])
	}
	if len(peers) != 0 {
		t.Errorf("want empty peers, got %d", len(peers))
	}
}

func TestPeersConnectionError(t *testing.T) {
	ts := serverWithSocket(t, "/nonexistent/yggdrasil.sock")
	status, _ := getJSON(t, ts.URL+"/api/peers")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", status)
	}
}
