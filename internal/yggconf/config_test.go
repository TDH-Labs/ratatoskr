package yggconf_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/yggconf"
)

// writeConfig writes a config file as the Python backend would (indent=2 JSON).
func writeConfig(t *testing.T, cfg map[string]any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadMissingFileIsNilNoError(t *testing.T) {
	cfg, err := yggconf.Read(filepath.Join(t.TempDir(), "nope.conf"))
	if err != nil {
		t.Fatalf("missing file should not error, got %v", err)
	}
	if cfg != nil {
		t.Errorf("missing file should yield nil config, got %v", cfg)
	}
}

func TestPersistPeerPreservesPrivateKey(t *testing.T) {
	const priv = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef00"
	path := writeConfig(t, map[string]any{
		"PrivateKey":        priv,
		"Peers":             []any{"tls://a.example:9001"},
		"Listen":            []any{"tls://0.0.0.0:9001"},
		"AllowedPublicKeys": []any{},
	})

	if !yggconf.PersistPeer(path, "tls://b.example:9001", true) {
		t.Fatal("PersistPeer(add) should report a change")
	}

	cfg, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg["PrivateKey"] != priv {
		t.Errorf("PrivateKey clobbered: got %v", cfg["PrivateKey"])
	}
	// Unrelated fields survive.
	if _, ok := cfg["Listen"]; !ok {
		t.Error("Listen field lost on rewrite")
	}
	peers := cfg["Peers"].([]any)
	if len(peers) != 2 {
		t.Fatalf("want 2 peers, got %v", peers)
	}
}

func TestPersistPeerAddIsIdempotent(t *testing.T) {
	path := writeConfig(t, map[string]any{"Peers": []any{"tls://a:9001"}})
	if yggconf.PersistPeer(path, "tls://a:9001", true) {
		t.Error("adding an existing peer should report no change")
	}
}

func TestPersistPeerRemove(t *testing.T) {
	path := writeConfig(t, map[string]any{"Peers": []any{"tls://a:9001", "tls://b:9001"}})
	if !yggconf.PersistPeer(path, "tls://a:9001", false) {
		t.Fatal("removing an existing peer should report a change")
	}
	cfg, _ := yggconf.Read(path)
	peers := cfg["Peers"].([]any)
	if len(peers) != 1 || peers[0] != "tls://b:9001" {
		t.Errorf("remove left wrong peers: %v", peers)
	}
	// Removing again is a no-op.
	if yggconf.PersistPeer(path, "tls://a:9001", false) {
		t.Error("removing an absent peer should report no change")
	}
}

func TestPersistPeerMissingConfigIsFalse(t *testing.T) {
	if yggconf.PersistPeer(filepath.Join(t.TempDir(), "nope.conf"), "tls://a:9001", true) {
		t.Error("PersistPeer on a missing config should return false, not crash")
	}
}

func TestRoundTripPreservesData(t *testing.T) {
	original := map[string]any{
		"PrivateKey":        "abc123",
		"Peers":             []any{"tls://a:9001"},
		"AllowedPublicKeys": []any{"key1", "key2"},
		"IfName":            "ygg0",
		"NodeInfo":          map[string]any{"name": "node-1"},
	}
	path := writeConfig(t, original)

	cfg, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yggconf.Write(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}

	// Compare semantically (key order is not significant in JSON).
	wantJSON, _ := json.Marshal(original)
	gotJSON, _ := json.Marshal(got)
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("round trip changed config:\n want %s\n got  %s", wantJSON, gotJSON)
	}
}

func TestWriteIsAtomicAndPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	if err := yggconf.Write(path, map[string]any{"PrivateKey": "x"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config perms = %o, want 600", perm)
	}
	// No leftover temp file.
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Error("temp file should not remain after write")
	}
}
