package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// jsonShape returns the response's top-level key set and, for each key, its
// JSON-decoded Go type (map[string]any decodes numbers as float64, so "same
// type" here means "same JSON type", exactly what frontend consumers care
// about) — not its value, which legitimately differs between a fake socket
// response and a real embedded node's identity.
func jsonShape(t *testing.T, srv http.Handler, method, path, body string) map[string]string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: want 200, got %d (body: %s)", method, path, rec.Code, rec.Body.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("%s %s: not a JSON object: %s", method, path, rec.Body.String())
	}
	shape := make(map[string]string, len(decoded))
	for k, v := range decoded {
		shape[k] = fmt.Sprintf("%T", v)
	}
	return shape
}

func shapeKeys(shape map[string]string) []string {
	keys := make([]string, 0, len(shape))
	for k := range shape {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Both handlers funnel every field through pick(result, default, keys...),
// which always emits the key (falling back to a typed default if the backend's
// raw map omits it) — so this test's real guarantee is narrower than it might
// look: it confirms handleSelf/handlePeers apply that uniform template
// identically regardless of backing Node (catching e.g. a future handler
// change that special-cases one backend), not that each backend's raw map
// individually populates every field with a real, non-default value. That
// deeper guarantee — the embedded core actually returns the right data — is
// covered separately in internal/yggnode/embedded_test.go (e.g.
// TestEmbeddedIdentityFromOnDiskKey cross-checks the real address/key against
// an independently-derived value, not just a default-shaped placeholder).

// TestModeEquivalenceSelfShape is Phase 5's mode-equivalence gate: /api/self's
// response shape (top-level keys and JSON types) must be identical whether the
// node is backed by the admin socket or the embedded core — the frontend must
// not be able to tell the difference.
func TestModeEquivalenceSelfShape(t *testing.T) {
	socket := jsonShape(t, contractServer(t, ""), "GET", "/api/self", "")
	embedded := jsonShape(t, embeddedContractServer(t), "GET", "/api/self", "")

	if !reflect.DeepEqual(shapeKeys(socket), shapeKeys(embedded)) {
		t.Fatalf("/api/self key sets differ:\n socket:   %v\n embedded: %v", shapeKeys(socket), shapeKeys(embedded))
	}
	for k, wantType := range socket {
		if gotType := embedded[k]; gotType != wantType {
			t.Errorf("/api/self[%q] type = %s (embedded), want %s (socket)", k, gotType, wantType)
		}
	}
}

// TestModeEquivalencePeersShape mirrors TestModeEquivalenceSelfShape for
// /api/peers, including the per-peer object's shape once a real peer exists on
// each side (normalizePeer's shape must match peerToMap's exactly). The socket
// mock is stateless — its canned getPeers response doesn't reflect a prior
// addPeer call — so it's given a canned non-empty peer directly, while the
// embedded side gets one via a real AddPeer (immediately visible in
// core.GetPeers(), even before any connection completes).
func TestModeEquivalencePeersShape(t *testing.T) {
	socketSrv := contractServerWithPeer(t)
	embeddedSrv := embeddedContractServer(t)

	req := httptest.NewRequest("POST", "/api/peers", strings.NewReader(`{"uri":"tls://x:9001"}`))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	embeddedSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("seed embedded addPeer: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	socket := jsonShape(t, socketSrv, "GET", "/api/peers", "")
	embedded := jsonShape(t, embeddedSrv, "GET", "/api/peers", "")
	if !reflect.DeepEqual(shapeKeys(socket), shapeKeys(embedded)) {
		t.Fatalf("/api/peers envelope key sets differ:\n socket:   %v\n embedded: %v", shapeKeys(socket), shapeKeys(embedded))
	}

	socketPeer := decodeFirstPeer(t, socketSrv)
	embeddedPeer := decodeFirstPeer(t, embeddedSrv)
	if !reflect.DeepEqual(shapeKeys(socketPeer), shapeKeys(embeddedPeer)) {
		t.Fatalf("per-peer key sets differ:\n socket:   %v\n embedded: %v", shapeKeys(socketPeer), shapeKeys(embeddedPeer))
	}
	for k, wantType := range socketPeer {
		if gotType := embeddedPeer[k]; gotType != wantType {
			t.Errorf("peer[%q] type = %s (embedded), want %s (socket)", k, gotType, wantType)
		}
	}
}

func decodeFirstPeer(t *testing.T, srv http.Handler) map[string]string {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/peers", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var body struct {
		Peers []map[string]any `json:"peers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /api/peers: %v (body: %s)", err, rec.Body.String())
	}
	if len(body.Peers) != 1 {
		t.Fatalf("want exactly 1 peer, got %d", len(body.Peers))
	}
	shape := make(map[string]string, len(body.Peers[0]))
	for k, v := range body.Peers[0] {
		shape[k] = fmt.Sprintf("%T", v)
	}
	return shape
}
