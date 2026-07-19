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

// testServer creates an httptest.Server backed by a temporary frontend root
// that mirrors the real frontend/out layout enough for static-serving tests.
func testServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	root := t.TempDir()

	// Minimal Next.js export layout.
	files := map[string]string{
		"index.html":            `<html><body>root</body></html>`,
		"404.html":              `<html><body>404</body></html>`,
		"manifest.webmanifest":  `{"name":"Ratatoskr"}`,
		"sw.js":                 `// service worker`,
		"icons/icon-192.png":    `PNG`,
		"_next/static/chunk.js": `// chunk`,
		// next.js exports /devices as devices/index.html
		"devices/index.html": `<html><body>devices</body></html>`,
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.Config{
		FrontendBuildDir: root,
		YggdrasilSocket:  "/nonexistent/yggdrasil.sock",
		BackendVersion:   "test",
		ListenAddr:       ":0",
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return ts, root
}

func TestStatusEndpoint(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("want JSON content-type, got %q", ct)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("status field: want \"ok\", got %v", body["status"])
	}
	if body["backend_version"] == nil {
		t.Error("backend_version missing from status response")
	}
	if _, ok := body["socket_exists"]; !ok {
		t.Error("socket_exists missing from status response")
	}
	if _, ok := body["socket_responsive"]; !ok {
		t.Error("socket_responsive missing from status response")
	}
	// Socket does not exist in test — should be disconnected.
	if body["yggdrasil_socket"] != "disconnected" {
		t.Errorf("want \"disconnected\", got %v", body["yggdrasil_socket"])
	}
}

func TestStaticRootIndex(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestStaticSWJS(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/sw.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "javascript") {
		t.Errorf("sw.js: want JS content-type, got %q", ct)
	}
}

func TestStaticManifestMIME(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/manifest.webmanifest")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "application/manifest+json") {
		t.Errorf("manifest: want application/manifest+json, got %q", ct)
	}
}

func TestStaticIconServed(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/icons/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestStaticNextChunk(t *testing.T) {
	ts, _ := testServer(t)

	resp, err := http.Get(ts.URL + "/_next/static/chunk.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestSPAFallback(t *testing.T) {
	ts, _ := testServer(t)

	// /some/unknown/client/route should fall back to index.html.
	resp, err := http.Get(ts.URL + "/some/unknown/client/route")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SPA fallback: want 200, got %d", resp.StatusCode)
	}
}

func TestExportedPageRoute(t *testing.T) {
	ts, _ := testServer(t)

	// Next.js static export: /devices → devices/index.html.
	resp, err := http.Get(ts.URL + "/devices")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exported page: want 200, got %d", resp.StatusCode)
	}
}
