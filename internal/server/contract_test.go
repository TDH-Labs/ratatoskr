package server_test

import (
	"crypto/ed25519"
	"encoding/hex"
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

// contractServer builds a Server whose mock admin socket answers the read verbs
// and whose state files live in a fresh temp dir, for full-route contract tests.
func contractServer(t *testing.T, peersURL string) *server.Server {
	t.Helper()
	dir := t.TempDir()
	sock := mockYggServer(t, map[string]map[string]any{
		"getSelf":    {"address": "200:1111::1", "key": "aabb"},
		"getPeers":   {"peers": []any{}},
		"addPeer":    {},
		"removePeer": {},
	})
	srv, err := server.New(config.Config{
		FrontendBuildDir: dir,
		YggdrasilSocket:  sock,
		YggdrasilConfig:  filepath.Join(dir, "ygg.conf"),
		AdminsStateFile:  filepath.Join(dir, "admins.json"),
		AuditFile:        filepath.Join(dir, "audit.log"),
		NetworkStateFile: filepath.Join(dir, "network.json"),
		DevicesFile:      filepath.Join(dir, "devices.json"),
		StateFile:        filepath.Join(dir, "state.json"),
		PublicAddress:    "203.0.113.5", // avoids a network lookup in /api/invite
		PeerListenPort:   "9001",
		PublicPeersURL:   peersURL,
		ListenAddr:       ":8080",
		BackendVersion:   "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// contractServerWithPeer is contractServer, but its mock getPeers response
// carries one raw admin-socket-shaped peer — for shape comparisons that need a
// non-empty peer list (the stateless mock otherwise always reports zero peers,
// since it doesn't track a prior addPeer call).
func contractServerWithPeer(t *testing.T) *server.Server {
	t.Helper()
	dir := t.TempDir()
	sock := mockYggServer(t, map[string]map[string]any{
		"getSelf": {"address": "200:1111::1", "key": "aabb"},
		"getPeers": {"peers": []any{
			map[string]any{"remote": "tls://x:9001", "ip": "200:2222::2", "key": "aabb", "up": true},
		}},
		"addPeer":    {},
		"removePeer": {},
	})
	srv, err := server.New(config.Config{
		FrontendBuildDir: dir,
		YggdrasilSocket:  sock,
		YggdrasilConfig:  filepath.Join(dir, "ygg.conf"),
		AdminsStateFile:  filepath.Join(dir, "admins.json"),
		AuditFile:        filepath.Join(dir, "audit.log"),
		NetworkStateFile: filepath.Join(dir, "network.json"),
		DevicesFile:      filepath.Join(dir, "devices.json"),
		StateFile:        filepath.Join(dir, "state.json"),
		ListenAddr:       ":8080",
		BackendVersion:   "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// embeddedContractServer builds a Server backed by a real in-process Yggdrasil
// core (EMBEDDED_YGG path) instead of a mock socket: a fresh ed25519 key seeds a
// real yggdrasil.conf on disk, IfName "none" keeps it privilege-free, and an
// empty MulticastInterfaces list keeps it hermetic (no real interface join).
// Like contractServer, a fresh server is built per case (see
// TestContractParityEmbedded) — the embedded core is genuinely stateful, unlike
// the mock socket, so the one case that needs a peer to already exist
// ("peers-del") primes it with a real add first rather than relying on
// leftover state from an earlier case.
func embeddedContractServer(t *testing.T) *server.Server {
	t.Helper()
	dir := t.TempDir()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 40)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	confPath := filepath.Join(dir, "yggdrasil.conf")
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","Peers":[],"Listen":[],` +
		`"AdminListen":"none","IfName":"none","MulticastInterfaces":[]}`
	if err := os.WriteFile(confPath, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(config.Config{
		FrontendBuildDir: dir,
		YggdrasilConfig:  confPath,
		EmbeddedYgg:      true,
		AdminsStateFile:  filepath.Join(dir, "admins.json"),
		AuditFile:        filepath.Join(dir, "audit.log"),
		NetworkStateFile: filepath.Join(dir, "network.json"),
		DevicesFile:      filepath.Join(dir, "devices.json"),
		StateFile:        filepath.Join(dir, "state.json"),
		PublicAddress:    "203.0.113.5",
		PeerListenPort:   "9001",
		ListenAddr:       ":8080",
		BackendVersion:   "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

type contractCase struct {
	name   string
	method string
	path   string
	body   string
	ok     []int    // acceptable status codes
	keys   []string // top-level keys that must be present
}

// contractCases is the shared route table for TestContractParity (socket mode,
// fresh server per case) and TestContractParityEmbedded (embedded mode, one
// shared server run through the table in order).
func contractCases() []contractCase {
	return []contractCase{
		{"status", "GET", "/api/status", "", []int{200}, []string{"status", "backend_version", "socket_path"}},
		{"self", "GET", "/api/self", "", []int{200}, []string{"address", "key", "subnet"}},
		{"peers-get", "GET", "/api/peers", "", []int{200}, []string{"peers"}},
		{"peers-add", "POST", "/api/peers", `{"uri":"tls://x:9001"}`, []int{200}, []string{"status", "uri", "persisted"}},
		{"peers-del", "DELETE", "/api/peers", `{"uri":"tls://x:9001"}`, []int{200}, []string{"status", "uri"}},
		{"invite", "GET", "/api/invite", "", []int{200}, []string{"qr_code", "peering_string", "address", "ygg_address", "source"}},
		{"exit-status", "GET", "/api/exit-node", "", []int{200}, []string{"enabled", "interface", "forwarding"}},
		// exit-node POST drives nftables/sysctl: 200 on Linux, 500 (unsupported) on the dev box.
		{"exit-set", "POST", "/api/exit-node", `{"enabled":false}`, []int{200, 500}, nil},
		{"client-status", "GET", "/api/client-exit", "", []int{200}, []string{"enabled", "prefix", "interface"}},
		{"client-disable", "POST", "/api/client-exit", `{"enabled":false}`, []int{200}, []string{"status"}},
		{"devices-list", "GET", "/api/devices", "", []int{200}, []string{"devices"}},
		{"devices-add", "POST", "/api/devices", `{"name":"Laptop","address":"200::1"}`, []int{201}, []string{"status", "device"}},
		{"devices-update-missing", "PUT", "/api/devices", `{}`, []int{400}, []string{"error"}},
		{"devices-remove", "DELETE", "/api/devices", `{"address":"200::1"}`, []int{200}, []string{"status", "removed"}},
		{"devices-hosts", "GET", "/api/devices/hosts", "", []int{200}, []string{"hosts"}},
		{"network-status", "GET", "/api/network", "", []int{200}, []string{"role", "firewall"}},
		{"network-create", "POST", "/api/network/create", `{"name":"owner"}`, []int{201}, []string{"role", "network_id"}},
		{"network-invite", "GET", "/api/network/invite", "", []int{400}, []string{"error"}},
		// owner_address ::1:<unused port> → connection refused fast → 202 pinned.
		{"network-join", "POST", "/api/network/join", `{"network_id":"0000000000000000000000000000000000000000000000000000000000000000","owner_address":"::1"}`, []int{202, 200}, []string{"status"}},
		{"join-request", "POST", "/api/network/join-request", `{"name":"p","ygg_address":"200::2","node_key":"z"}`, []int{400}, []string{"error"}},
		{"roster", "GET", "/api/network/roster", "", []int{404}, []string{"error"}},
		{"approve", "POST", "/api/network/approve", `{"node_key":"z"}`, []int{400}, []string{"error"}},
		{"deny", "POST", "/api/network/deny", `{"node_key":"z"}`, []int{400}, []string{"error"}},
		{"revoke", "POST", "/api/network/revoke", `{"node_key":"z"}`, []int{400}, []string{"error"}},
		{"sync", "POST", "/api/network/sync", "", []int{400}, []string{"error"}},
		{"enforcement", "POST", "/api/network/enforcement", `{"enabled":false}`, []int{400}, []string{"error"}},
		{"private-mode", "POST", "/api/network/private-mode", `{"enabled":false}`, []int{400}, []string{"error"}},
		{"export-key", "GET", "/api/network/export-key", "", []int{400}, []string{"error"}},
		{"import-key", "POST", "/api/network/import-key", `{}`, []int{400}, []string{"error"}},
		{"leave", "POST", "/api/network/leave", "", []int{200}, []string{"role"}},
		{"admin-list", "GET", "/api/admin/devices", "", []int{200}, []string{"devices"}},
		{"admin-add", "POST", "/api/admin/devices", `{"name":"p","address":"200:2222::2"}`, []int{201}, []string{"token", "device"}},
		{"admin-revoke-missing", "DELETE", "/api/admin/devices/nope123", "", []int{404}, []string{"error"}},
	}
}

// TestContractParity exercises every API route once and asserts the response
// status is in the expected set and carries the documented top-level keys —
// the shape/status parity the frontend depends on (backend/API.md). Each case
// gets a fresh socket-backed server since the mock is stateless.
func TestContractParity(t *testing.T) {
	for _, c := range contractCases() {
		t.Run(c.name, func(t *testing.T) {
			assertContractCase(t, contractServer(t, ""), c)
		})
	}
}

// TestContractParityEmbedded runs the identical route table against a real
// embedded core (EMBEDDED_YGG) instead of the mock socket — Phase 5's "contract
// tests green in both modes" gate. Each case still gets a fresh server, exactly
// like TestContractParity; the one case a real (stateful) core behaves
// differently for is "peers-del", which the mock lets succeed unconditionally
// but a real core correctly errors on (ErrLinkNotConfigured) if the peer was
// never added — so that one case primes state via a real add first, mirroring
// how a client would actually use the API rather than special-casing the
// expected status.
func TestContractParityEmbedded(t *testing.T) {
	for _, c := range contractCases() {
		t.Run(c.name, func(t *testing.T) {
			srv := embeddedContractServer(t)
			if c.name == "peers-del" {
				primeReq := httptest.NewRequest("POST", "/api/peers", strings.NewReader(c.body))
				primeReq.RemoteAddr = "127.0.0.1:5555"
				primeRec := httptest.NewRecorder()
				srv.ServeHTTP(primeRec, primeReq)
				if primeRec.Code != http.StatusOK {
					t.Fatalf("priming add before peers-del: status %d (body: %s)", primeRec.Code, primeRec.Body.String())
				}
			}
			assertContractCase(t, srv, c)
		})
	}
}

func assertContractCase(t *testing.T, srv *server.Server, c contractCase) {
	t.Helper()
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	req.RemoteAddr = "127.0.0.1:5555" // loopback: passes localOnly/requireAdmin
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if !contains(c.ok, rec.Code) {
		t.Fatalf("%s %s: status %d not in %v (body: %s)", c.method, c.path, rec.Code, c.ok, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("%s %s: content-type %q is not JSON", c.method, c.path, ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s: body is not a JSON object: %s", c.method, c.path, rec.Body.String())
	}
	for _, k := range c.keys {
		if _, ok := body[k]; !ok {
			t.Errorf("%s %s: response missing key %q (body: %s)", c.method, c.path, k, rec.Body.String())
		}
	}
}

// TestContractBootstrap covers /api/bootstrap, which needs a public-peers feed.
func TestContractBootstrap(t *testing.T) {
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"United States": map[string]any{"tls://us1.example:9001": map[string]any{}},
		})
	}))
	t.Cleanup(feed.Close)

	srv := contractServer(t, feed.URL)
	req := httptest.NewRequest("POST", "/api/bootstrap", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "bootstrapped" {
		t.Errorf("bootstrap status = %v", body["status"])
	}
}

// TestContractGuards confirms the off-mesh / no-token rejections on a guarded
// route are wired for every requireAdmin endpoint (spot-checked here).
func TestContractGuards(t *testing.T) {
	srv := contractServer(t, "")
	guarded := []string{"/api/network/approve", "/api/network/revoke", "/api/network/sync"}
	for _, path := range guarded {
		// non-mesh LAN caller -> 403
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.RemoteAddr = "192.168.1.50:5555"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s from LAN: want 403, got %d", path, rec.Code)
		}
	}
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
