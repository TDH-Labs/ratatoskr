package yggconf_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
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
	dir := t.TempDir()
	path := filepath.Join(dir, "yggdrasil.conf")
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
	// No leftover temp file of any name (the unique os.CreateTemp name, not
	// just the old fixed "path.tmp").
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(path) {
			t.Errorf("leftover temp file after write: %s", e.Name())
		}
	}
}

// TestWriteDoesNotFollowPredictableTempSymlink is a regression test for a
// pen-test finding: Write used to build the temp file at a fixed, predictable
// "path.tmp" name and open it with os.WriteFile (which follows symlinks) — a
// pre-planted symlink there could redirect the write to an arbitrary file.
// Write now uses os.CreateTemp for a unique name, so a symlink pre-planted at
// the old predictable path is simply never touched.
func TestWriteDoesNotFollowPredictableTempSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "yggdrasil.conf")
	decoy := filepath.Join(dir, "decoy")
	if err := os.WriteFile(decoy, []byte("do not touch"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(decoy, path+".tmp"); err != nil {
		t.Fatal(err)
	}

	if err := yggconf.Write(path, map[string]any{"PrivateKey": "x"}); err != nil {
		t.Fatal(err)
	}

	decoyContent, err := os.ReadFile(decoy)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoyContent) != "do not touch" {
		t.Errorf("decoy file was modified via the predictable-temp-path symlink: %q", decoyContent)
	}
	cfg, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg["PrivateKey"] != "x" {
		t.Errorf("config was not written to the real path: %v", cfg)
	}
}

// TestPersistPeerConcurrentNoLostWrites is a regression test for a pen-test
// finding: PersistPeer's read-modify-write had no lock, so concurrent calls
// (e.g. two peers added at once) could each read the same pre-mutation
// document and one's write would silently clobber the other's.
func TestPersistPeerConcurrentNoLostWrites(t *testing.T) {
	path := writeConfig(t, map[string]any{"Peers": []any{}})

	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		uri := "tls://peer" + string(rune('a'+i)) + ":9001"
		wg.Add(1)
		go func(uri string) {
			defer wg.Done()
			yggconf.PersistPeer(path, uri, true)
		}(uri)
	}
	wg.Wait()

	cfg, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	peers, _ := cfg["Peers"].([]any)
	if len(peers) != n {
		t.Errorf("lost update: expected %d peers after %d concurrent adds, got %d", n, n, len(peers))
	}
}

// TestUpdateAndPersistPeerShareTheLock is a regression test for a pen-test
// finding: applyPrivateMode's direct Read/Write raced PersistPeer's own
// read-modify-write on the same file. Update and PersistPeer now share one
// lock, so interleaving calls to both must not lose either's change.
func TestUpdateAndPersistPeerShareTheLock(t *testing.T) {
	path := writeConfig(t, map[string]any{"Peers": []any{}, "AllowedPublicKeys": []any{}})

	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		uri := "tls://peer" + string(rune('a'+i)) + ":9001"
		wg.Add(1)
		go func(uri string) {
			defer wg.Done()
			yggconf.PersistPeer(path, uri, true)
		}(uri)
	}
	for i := 0; i < n; i++ {
		key := "key-" + string(rune('a'+i))
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			yggconf.Update(path, func(cfg map[string]any) error {
				keys, _ := cfg["AllowedPublicKeys"].([]any)
				cfg["AllowedPublicKeys"] = append(keys, key)
				return nil
			})
		}(key)
	}
	wg.Wait()

	cfg, err := yggconf.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	peers, _ := cfg["Peers"].([]any)
	if len(peers) != n {
		t.Errorf("lost peer update: expected %d peers, got %d", n, len(peers))
	}
	keys, _ := cfg["AllowedPublicKeys"].([]any)
	if len(keys) != n {
		t.Errorf("lost AllowedPublicKeys update: expected %d keys, got %d", n, len(keys))
	}
}

func TestUpdateMissingConfigIsError(t *testing.T) {
	err := yggconf.Update(filepath.Join(t.TempDir(), "nope.conf"), func(cfg map[string]any) error {
		t.Error("fn should not be called for a missing config")
		return nil
	})
	if err == nil {
		t.Error("Update on a missing config should return an error, not silently start from empty")
	}
}
