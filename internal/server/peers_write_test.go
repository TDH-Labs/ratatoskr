package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// serverFull builds a test server with a mock admin socket, a writable config
// path, and a public-peers URL (for bootstrap).
func serverFull(t *testing.T, sock, configPath, peersURL string) *httptest.Server {
	t.Helper()
	cfg := config.Config{
		FrontendBuildDir: t.TempDir(),
		YggdrasilSocket:  sock,
		YggdrasilConfig:  configPath,
		PublicPeersURL:   peersURL,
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

func doJSON(t *testing.T, method, url, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// writeTempConfig writes a JSON config and returns its path.
func writeTempConfig(t *testing.T, cfg map[string]any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	data, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readPeers(t *testing.T, path string) []any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	json.Unmarshal(data, &cfg)
	peers, _ := cfg["Peers"].([]any)
	return peers
}

func TestAddPeerSuccessAndPersists(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{"addPeer": {}})
	cfgPath := writeTempConfig(t, map[string]any{"PrivateKey": "k", "Peers": []any{}})
	ts := serverFull(t, sock, cfgPath, "")

	status, body := doJSON(t, http.MethodPost, ts.URL+"/api/peers", `{"uri":"tls://new.example:9001"}`)
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	if body["status"] != "peer_added" || body["uri"] != "tls://new.example:9001" {
		t.Errorf("unexpected body: %v", body)
	}
	if body["persisted"] != true {
		t.Errorf("persisted = %v, want true", body["persisted"])
	}
	peers := readPeers(t, cfgPath)
	if len(peers) != 1 || peers[0] != "tls://new.example:9001" {
		t.Errorf("config peers not persisted: %v", peers)
	}
}

func TestAddPeerMissingURI(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{"addPeer": {}})
	ts := serverFull(t, sock, writeTempConfig(t, map[string]any{}), "")
	status, body := doJSON(t, http.MethodPost, ts.URL+"/api/peers", `{}`)
	if status != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", status)
	}
	if body["error"] == nil {
		t.Error("missing error message")
	}
}

func TestAddPeerSocketError(t *testing.T) {
	ts := serverFull(t, "/nonexistent/ygg.sock", writeTempConfig(t, map[string]any{}), "")
	status, _ := doJSON(t, http.MethodPost, ts.URL+"/api/peers", `{"uri":"tls://x:9001"}`)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", status)
	}
}

func TestRemovePeerSuccessAndPersists(t *testing.T) {
	sock := mockYggServer(t, map[string]map[string]any{"removePeer": {}})
	cfgPath := writeTempConfig(t, map[string]any{"Peers": []any{"tls://gone:9001", "tls://keep:9001"}})
	ts := serverFull(t, sock, cfgPath, "")

	status, body := doJSON(t, http.MethodDelete, ts.URL+"/api/peers", `{"uri":"tls://gone:9001"}`)
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	if body["status"] != "peer_removed" {
		t.Errorf("unexpected body: %v", body)
	}
	peers := readPeers(t, cfgPath)
	if len(peers) != 1 || peers[0] != "tls://keep:9001" {
		t.Errorf("peer not removed from config: %v", peers)
	}
}

func TestBootstrapSuccess(t *testing.T) {
	// Public peers feed: country -> {uri: meta}.
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"United States": map[string]any{
				"tls://us1.example:9001": map[string]any{},
				"tls://us2.example:9001": map[string]any{},
			},
			"Germany":    map[string]any{"tls://de1.example:9001": map[string]any{}},
			"Antarctica": map[string]any{"tls://aq1.example:9001": map[string]any{}},
		})
	}))
	t.Cleanup(feed.Close)

	sock := mockYggServer(t, map[string]map[string]any{"addPeer": {}})
	cfgPath := writeTempConfig(t, map[string]any{"Peers": []any{}})
	ts := serverFull(t, sock, cfgPath, feed.URL)

	status, body := doJSON(t, http.MethodPost, ts.URL+"/api/bootstrap", "")
	if status != http.StatusOK {
		t.Fatalf("want 200, got %d (%v)", status, body)
	}
	if body["status"] != "bootstrapped" {
		t.Errorf("status = %v", body["status"])
	}
	added, _ := body["peers_added"].([]any)
	if len(added) == 0 || len(added) > 3 {
		t.Errorf("peers_added should be 1..3, got %d", len(added))
	}
	// Preferred-region filter should never pick the Antarctica peer.
	for _, a := range added {
		if a == "tls://aq1.example:9001" {
			t.Error("bootstrap picked a non-preferred-region peer despite preferred ones existing")
		}
	}
	// Added peers are persisted.
	if len(readPeers(t, cfgPath)) != len(added) {
		t.Errorf("persisted count != added count")
	}
}

func TestBootstrapFetchFailure(t *testing.T) {
	// Point at a server that 500s.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(bad.Close)
	sock := mockYggServer(t, map[string]map[string]any{"addPeer": {}})
	ts := serverFull(t, sock, writeTempConfig(t, map[string]any{}), bad.URL)
	status, body := doJSON(t, http.MethodPost, ts.URL+"/api/bootstrap", "")
	if status != http.StatusBadGateway {
		t.Fatalf("want 502, got %d (%v)", status, body)
	}
}

func TestBootstrapNoPeers(t *testing.T) {
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{}) // empty feed
	}))
	t.Cleanup(feed.Close)
	sock := mockYggServer(t, map[string]map[string]any{"addPeer": {}})
	ts := serverFull(t, sock, writeTempConfig(t, map[string]any{}), feed.URL)
	status, body := doJSON(t, http.MethodPost, ts.URL+"/api/bootstrap", "")
	if status != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", status)
	}
	if body["error"] != "No public peers available" {
		t.Errorf("error = %v", body["error"])
	}
}
