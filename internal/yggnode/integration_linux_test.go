//go:build linux && integration

// Live validation for the embedded Yggdrasil node. Excluded from the standing
// gate (needs the `integration` build tag); run on a real Linux host — for this
// project, the user's Umbrel server — ideally in a privileged container:
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -tags integration -run Live ./internal/yggnode/
//
// TestLiveEmbeddedSession needs no privilege or internet (two in-process nodes
// peer over loopback TLS). TestLiveEmbeddedTUN needs NET_ADMIN (it opens a real
// kernel interface). TestLiveEmbeddedMulticastRealInterfaces needs no special
// privilege but wants real interfaces present (any container has at least lo).
package yggnode

import (
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConf(t *testing.T, seedByte byte, listen, peers, ifname string) string {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = seedByte + byte(i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `",` +
		`"Listen":[` + listen + `],"Peers":[` + peers + `],` +
		`"AdminListen":"none","IfName":"` + ifname + `"}`
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func peerUp(t *testing.T, n *EmbeddedNode) bool {
	t.Helper()
	res, err := n.Peers()
	if err != nil {
		t.Fatalf("Peers: %v", err)
	}
	list, _ := res["peers"].([]any)
	for _, p := range list {
		if m, ok := p.(map[string]any); ok && m["up"] == true {
			return true
		}
	}
	return false
}

// TestLiveEmbeddedSession proves the embedded core forms a REAL Yggdrasil
// session: node B dials node A over loopback TLS and both report the other as an
// up peer. Self-contained — no internet, no privilege (IfName "none").
func TestLiveEmbeddedSession(t *testing.T) {
	const listen = `"tls://127.0.0.1:39001"`
	aPath := writeConf(t, 1, listen, "", "none")
	bPath := writeConf(t, 100, "", listen, "none")

	a, err := NewEmbeddedNode(aPath, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("node A: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := NewEmbeddedNode(bPath, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("node B: %v", err)
	}
	t.Cleanup(func() { b.Close() })

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if peerUp(t, a) && peerUp(t, b) {
			// Distinct, self-certifying identities also confirm real crypto setup.
			sa, _ := a.Self()
			sb, _ := b.Self()
			if sa["address"] == sb["address"] {
				t.Fatalf("nodes share an address %v — keys not distinct", sa["address"])
			}
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the embedded nodes to peer")
}

// TestLiveEmbeddedTUN opens a real kernel interface and asserts it exists, is
// up, and carries the node's derived Yggdrasil address; Close tears it down.
// Requires NET_ADMIN.
func TestLiveEmbeddedTUN(t *testing.T) {
	const ifname = "yggtest0"
	path := writeConf(t, 5, "", "", ifname)
	n, err := NewEmbeddedNode(path, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("NewEmbeddedNode: %v", err)
	}
	if err := n.StartTUN(); err != nil {
		n.Close()
		t.Fatalf("StartTUN(%s): %v", ifname, err)
	}

	if !n.TUNStarted() {
		t.Error("TUNStarted() should be true for a real interface")
	}
	iface, err := net.InterfaceByName(ifname)
	if err != nil {
		n.Close()
		t.Fatalf("interface %s not found: %v", ifname, err)
	}
	want := n.core.Address().String()
	addrs, _ := iface.Addrs()
	found := false
	for _, a := range addrs {
		if ip, _, _ := net.ParseCIDR(a.String()); ip != nil && ip.String() == want {
			found = true
		}
	}
	if !found {
		t.Errorf("interface %s missing derived address %s (has %v)", ifname, want, addrs)
	}

	n.Close()
	if _, err := net.InterfaceByName(ifname); err == nil {
		t.Errorf("interface %s should be gone after Close", ifname)
	}
}

// TestLiveEmbeddedMulticastRealInterfaces proves multicast LAN discovery wires
// up against the REAL default config (no explicit MulticastInterfaces — Linux
// defaults to Regex ".*", matching upstream cmd/yggdrasil exactly) and binds to
// at least one real interface (every container has "lo" at minimum).
func TestLiveEmbeddedMulticastRealInterfaces(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(50 + i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	// Deliberately omit MulticastInterfaces so the Linux platform default
	// (".*", Beacon+Listen true) applies, exactly as it would for a real config.
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","AdminListen":"none","IfName":"none"}`
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := NewEmbeddedNode(path, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("NewEmbeddedNode: %v", err)
	}
	t.Cleanup(func() { n.Close() })

	if err := n.StartMulticast(); err != nil {
		t.Fatalf("StartMulticast: %v", err)
	}
	if !n.MulticastStarted() {
		t.Fatal("MulticastStarted() should be true")
	}
	if got := len(n.multicast.Interfaces()); got == 0 {
		t.Error("expected multicast to match at least one real interface (e.g. lo), matched 0")
	}
}
