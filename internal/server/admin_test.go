package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// adminServer builds a Server with temp state files and a getSelf-answering
// mock admin socket, so create/enroll flows work.
func adminServer(t *testing.T) *server.Server {
	t.Helper()
	dir := t.TempDir()
	sock := mockYggServer(t, map[string]map[string]any{
		"getSelf": {"address": "200:1111::1", "key": "aabb"},
	})
	return server.New(config.Config{
		FrontendBuildDir: dir,
		YggdrasilSocket:  sock,
		AdminsStateFile:  filepath.Join(dir, "admins.json"),
		AuditFile:        filepath.Join(dir, "audit.log"),
		NetworkStateFile: filepath.Join(dir, "network.json"),
		ListenAddr:       ":8080",
		BackendVersion:   "test",
	})
}

const (
	loopback = "127.0.0.1:5555"
	meshA    = "[200:2222::2]:5555"
	meshB    = "[200:9999::9]:5555"
	lan      = "192.168.1.50:5555"
)

func call(t *testing.T, srv http.Handler, method, path, body, remoteAddr, bearer string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = remoteAddr
	// csrfMiddleware requires a JSON content type on state-changing requests
	// (see csrf.go); real clients always send it.
	r.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, r)
	var m map[string]any
	json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func enroll(t *testing.T, srv http.Handler) (token, id string) {
	t.Helper()
	code, body := call(t, srv, http.MethodPost, "/api/admin/devices",
		`{"name":"phone","address":"200:2222::2"}`, loopback, "")
	if code != http.StatusCreated {
		t.Fatalf("enroll: want 201, got %d (%v)", code, body)
	}
	token, _ = body["token"].(string)
	dev, _ := body["device"].(map[string]any)
	id, _ = dev["id"].(string)
	return token, id
}

// ports test_enrollment_is_loopback_only
func TestEnrollmentLoopbackOnly(t *testing.T) {
	srv := adminServer(t)
	code, _ := call(t, srv, http.MethodPost, "/api/admin/devices", `{"name":"x"}`, meshA, "")
	if code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", code)
	}
}

// The pairing QR encodes {base_url, token} so a phone can import a "Connect to
// a node" config without hand-typing the credential.
func TestAdminAddIncludesPairingQR(t *testing.T) {
	srv := adminServer(t)
	code, body := call(t, srv, http.MethodPost, "/api/admin/devices",
		`{"name":"phone","address":"200:2222::2"}`, loopback, "")
	if code != http.StatusCreated {
		t.Fatalf("enroll: want 201, got %d (%v)", code, body)
	}
	qr, _ := body["pairing_qr"].(string)
	if !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Errorf("pairing_qr = %q, want a PNG data URI", qr)
	}
	baseURL, _ := body["base_url"].(string)
	if baseURL == "" {
		t.Error("base_url should be populated when node identity is available")
	}
}

// ports test_enroll_then_admin_over_mesh
func TestEnrollThenAdminOverMesh(t *testing.T) {
	srv := adminServer(t)
	code, body := call(t, srv, http.MethodPost, "/api/admin/devices",
		`{"name":"phone","address":"200:2222::2"}`, loopback, "")
	if code != http.StatusCreated {
		t.Fatalf("enroll: want 201, got %d (%v)", code, body)
	}
	token, _ := body["token"].(string)
	if !strings.HasPrefix(token, "rk_") {
		t.Errorf("token = %q", token)
	}
	dev := body["device"].(map[string]any)
	if dev["claimed"] != true {
		t.Errorf("bound device should be claimed, got %v", dev["claimed"])
	}
	// The phone drives create over the mesh with the token.
	code, body = call(t, srv, http.MethodPost, "/api/network/create", `{"name":"owner"}`, meshA, token)
	if code != http.StatusCreated {
		t.Fatalf("admin-over-mesh create: want 201, got %d (%v)", code, body)
	}
}

// ports test_admin_token_rejected_from_other_address
func TestAdminTokenRejectedFromOtherAddress(t *testing.T) {
	srv := adminServer(t)
	token, _ := enroll(t, srv)
	code, _ := call(t, srv, http.MethodPost, "/api/network/enforcement", `{"enabled":false}`, meshB, token)
	if code != http.StatusUnauthorized {
		t.Fatalf("token from other address: want 401, got %d", code)
	}
}

// ports test_list_never_leaks_token
func TestListNeverLeaksToken(t *testing.T) {
	srv := adminServer(t)
	enroll(t, srv)
	code, body := call(t, srv, http.MethodGet, "/api/admin/devices", "", loopback, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d", code)
	}
	devs, _ := body["devices"].([]any)
	if len(devs) != 1 {
		t.Fatalf("want 1 device, got %d", len(devs))
	}
	d := devs[0].(map[string]any)
	if _, ok := d["token"]; ok {
		t.Error("list leaked token")
	}
	if _, ok := d["token_sha256"]; ok {
		t.Error("list leaked token hash")
	}
}

// ports test_revoke_endpoint
func TestRevokeEndpoint(t *testing.T) {
	srv := adminServer(t)
	_, id := enroll(t, srv)
	code, _ := call(t, srv, http.MethodDelete, "/api/admin/devices/"+id, "", loopback, "")
	if code != http.StatusOK {
		t.Fatalf("revoke: want 200, got %d", code)
	}
	code, _ = call(t, srv, http.MethodDelete, "/api/admin/devices/"+id, "", loopback, "")
	if code != http.StatusNotFound {
		t.Fatalf("revoke again: want 404, got %d", code)
	}
}

// ports test_management_endpoint_rejects_mesh_caller_without_token
func TestManagementRejectsMeshNoToken(t *testing.T) {
	srv := adminServer(t)
	code, _ := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"x"}`, meshA, "")
	if code != http.StatusUnauthorized {
		t.Fatalf("mesh without token: want 401, got %d", code)
	}
}

// ports test_management_endpoint_rejects_non_mesh_caller
func TestManagementRejectsNonMesh(t *testing.T) {
	srv := adminServer(t)
	code, _ := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"x"}`, lan, "")
	if code != http.StatusForbidden {
		t.Fatalf("non-mesh caller: want 403, got %d", code)
	}
}

// ports test_key_export_stays_loopback_only
func TestKeyExportLoopbackOnly(t *testing.T) {
	srv := adminServer(t)
	token, _ := enroll(t, srv)
	code, _ := call(t, srv, http.MethodPost, "/api/network/export-key", `{"passphrase":"x"}`, meshA, token)
	if code != http.StatusForbidden {
		t.Fatalf("export-key off loopback: want 403, got %d", code)
	}
}

// ports test_join_request_is_mesh_reachable
func TestJoinRequestMeshReachable(t *testing.T) {
	srv := adminServer(t)
	// No network exists yet → the handler returns 400, proving the loopback
	// guard did NOT block it (would be 403).
	// ygg_address must be the caller's own (self-certifying) source address —
	// meshA is [200:2222::2]:5555.
	code, _ := call(t, srv, http.MethodPost, "/api/network/join-request",
		`{"name":"p","ygg_address":"200:2222::2","node_key":"z"}`, meshA, "")
	if code != http.StatusBadRequest {
		t.Fatalf("join-request over mesh: want 400, got %d", code)
	}
}

// ports test_create_flow
func TestNetworkCreateFlowLoopback(t *testing.T) {
	srv := adminServer(t)
	code, body := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"owner"}`, loopback, "")
	if code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%v)", code, body)
	}
	if body["role"] != "owner" {
		t.Errorf("role = %v, want owner", body["role"])
	}
}
