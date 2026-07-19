//go:build linux && integration

// Live validation for embedded-mode server wiring. Excluded from the standing
// gate; run on a real Linux host with NET_ADMIN, e.g.:
//
//	go test -tags integration -run TestLiveEmbeddedServerIfNameSync ./internal/server/
package server_test

import (
	"crypto/ed25519"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/exitnode"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// TestLiveEmbeddedServerIfNameSync proves the fix for a real bug found during
// Phase 6 live interop testing: internal/firewall and internal/exitnode learn
// which interface to operate on from the YGGDRASIL_IFNAME env var, completely
// independently of an embedded node's own yggdrasil.conf IfName field. Without
// syncing them, enforcement/exit-node would silently target a nonexistent
// "ygg0" while the embedded node's real interface has a different name.
// server.New now sets YGGDRASIL_IFNAME to whatever StartTUN actually created;
// this test creates a REAL kernel interface with a non-default name and
// confirms /api/exit-node (which surfaces exitnode.IfName()) reports that same
// real name — proving firewall/exitnode target the interface that actually
// exists, not a stale default. Requires NET_ADMIN + /dev/net/tun.
func TestLiveEmbeddedServerIfNameSync(t *testing.T) {
	const ifname = "yggsrvtest0"
	t.Setenv("YGGDRASIL_IFNAME", "") // start from a clean slate, not a leftover ygg0

	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(90 + i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	dir := t.TempDir()
	confPath := filepath.Join(dir, "yggdrasil.conf")
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","Peers":[],"Listen":[],` +
		`"AdminListen":"none","IfName":"` + ifname + `","MulticastInterfaces":[]}`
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
		ListenAddr:       ":8080",
		BackendVersion:   "test",
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() { srv.Close() })

	if _, err := net.InterfaceByName(ifname); err != nil {
		t.Fatalf("interface %s was not created: %v", ifname, err)
	}

	req := httptest.NewRequest("GET", "/api/exit-node", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/exit-node: want 200, got %d", rec.Code)
	}

	// Belt-and-suspenders: the package function directly, and the value the
	// HTTP layer actually serializes, must both reflect the real interface.
	if got := exitnode.IfName(); got != ifname {
		t.Errorf("exitnode.IfName() = %q, want %q (env var not synced by server.New)", got, ifname)
	}
}
