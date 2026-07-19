package yggnode

import (
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// fixedNode writes a yggdrasil.conf with a deterministic PrivateKey and returns
// a started EmbeddedNode plus the ed25519 public key independently derived from
// that private key (via crypto/ed25519, NOT via yggdrasil) so identity can be
// cross-checked. The node is Closed via t.Cleanup.
func fixedNode(t *testing.T) (*EmbeddedNode, ed25519.PublicKey) {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	wantPub := priv.Public().(ed25519.PublicKey)

	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","Peers":[],"Listen":[],"AdminListen":"none"}`
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}

	node, err := NewEmbeddedNode(path, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("NewEmbeddedNode: %v", err)
	}
	t.Cleanup(func() { node.Close() })
	return node, wantPub
}

// The on-disk PrivateKey must drive the node's identity. We derive the expected
// public key independently with crypto/ed25519 and require the embedded core to
// report the same key — proving PrivateKey preservation end to end.
func TestEmbeddedIdentityFromOnDiskKey(t *testing.T) {
	node, wantPub := fixedNode(t)

	if got := hex.EncodeToString(node.core.PublicKey()); got != hex.EncodeToString(wantPub) {
		t.Fatalf("PublicKey = %s, want %s", got, hex.EncodeToString(wantPub))
	}

	self, err := node.Self()
	if err != nil {
		t.Fatalf("Self: %v", err)
	}
	if self["key"] != hex.EncodeToString(wantPub) {
		t.Errorf("self.key = %v, want %s", self["key"], hex.EncodeToString(wantPub))
	}
	addr, _ := self["address"].(string)
	ip := net.ParseIP(addr)
	if ip == nil {
		t.Fatalf("self.address %q is not an IP", addr)
	}
	// Yggdrasil addresses live in 0200::/7.
	_, yggRange, _ := net.ParseCIDR("200::/7")
	if !yggRange.Contains(ip) {
		t.Errorf("self.address %s not in 0200::/7", addr)
	}
	if self["address"] != node.core.Address().String() {
		t.Errorf("self.address %v != core.Address() %v", self["address"], node.core.Address().String())
	}
	for _, k := range []string{"subnet", "build_name", "build_version"} {
		if s, _ := self[k].(string); s == "" {
			t.Errorf("self.%s is empty", k)
		}
	}
}

// Rebuilding from the same on-disk key must yield the same address (identity is
// stable across restarts — the core requirement for config compatibility).
func TestEmbeddedIdentityDeterministic(t *testing.T) {
	n1, _ := fixedNode(t)
	n2, _ := fixedNode(t)
	if n1.core.Address().String() != n2.core.Address().String() {
		t.Errorf("address not deterministic: %s vs %s",
			n1.core.Address().String(), n2.core.Address().String())
	}
}

func TestEmbeddedPeersEmptyInitially(t *testing.T) {
	node, _ := fixedNode(t)
	peers, err := node.Peers()
	if err != nil {
		t.Fatalf("Peers: %v", err)
	}
	list, ok := peers["peers"].([]any)
	if !ok {
		t.Fatalf("peers.peers is %T, want []any", peers["peers"])
	}
	if len(list) != 0 {
		t.Errorf("want 0 peers initially, got %d", len(list))
	}
}

func TestEmbeddedAddPeerValidatesURI(t *testing.T) {
	node, _ := fixedNode(t)
	// A syntactically invalid URI must error (mapped to 5xx by the HTTP layer).
	if err := node.AddPeer("://not a uri"); err == nil {
		t.Error("AddPeer accepted a malformed URI")
	}
	// A well-formed peer URI registers without error (connection is async).
	if err := node.AddPeer("tls://198.51.100.7:9001"); err != nil {
		t.Errorf("AddPeer valid URI: %v", err)
	}
	if err := node.RemovePeer("tls://198.51.100.7:9001"); err != nil {
		t.Errorf("RemovePeer valid URI: %v", err)
	}
}

// nodeWithIfName writes a config with the given IfName and a fixed key, then
// builds a started node (closed via t.Cleanup).
func nodeWithIfName(t *testing.T, ifname string) *EmbeddedNode {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 7)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","Peers":[],"Listen":[],"AdminListen":"none","IfName":"` + ifname + `"}`
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	node, err := NewEmbeddedNode(path, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("NewEmbeddedNode: %v", err)
	}
	t.Cleanup(func() { node.Close() })
	return node
}

// StartTUN with IfName "none" wires the TUN adapter WITHOUT opening a kernel
// interface — the cross-platform userspace path (no NET_ADMIN). It must be
// idempotent, must not report a started interface, and identity/peers must keep
// working. Creating a real ygg0 is validated live on the Umbrel host.
func TestEmbeddedStartTUNNoneIsUserspace(t *testing.T) {
	node := nodeWithIfName(t, "none")

	if err := node.StartTUN(); err != nil {
		t.Fatalf("StartTUN(none): %v", err)
	}
	if node.TUNStarted() {
		t.Error("IfName none must not open a kernel interface")
	}
	if err := node.StartTUN(); err != nil {
		t.Fatalf("StartTUN not idempotent: %v", err)
	}
	if _, err := node.Self(); err != nil {
		t.Fatalf("Self after StartTUN: %v", err)
	}
	// Regression: TUNName() used to panic here — tun.Name() dereferences an
	// iface that's never set up on the "none"/"dummy" userspace path, and
	// n.tun is non-nil even then, so a nil check on n.tun alone wasn't enough.
	if name := node.TUNName(); name != "" {
		t.Errorf("TUNName() = %q, want \"\" for the none/userspace path", name)
	}
}

// StartTUN on a zero-value node is guarded, not a panic.
func TestEmbeddedStartTUNZeroValueGuarded(t *testing.T) {
	var n EmbeddedNode
	if err := n.StartTUN(); err == nil {
		t.Error("zero-value StartTUN should error")
	}
}

// nodeWithMulticastRegex writes a config with a fixed key and a single
// MulticastInterfaces entry using the given regex, then builds a started node
// (closed via t.Cleanup).
func nodeWithMulticastRegex(t *testing.T, regex string) *EmbeddedNode {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 13)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	path := filepath.Join(t.TempDir(), "yggdrasil.conf")
	conf := `{"PrivateKey":"` + hex.EncodeToString(priv) + `","Peers":[],"Listen":[],` +
		`"AdminListen":"none","IfName":"none","MulticastInterfaces":[` +
		`{"Regex":"` + regex + `","Beacon":true,"Listen":true,"Port":0,"Priority":0}]}`
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	node, err := NewEmbeddedNode(path, NewLogger(io.Discard))
	if err != nil {
		t.Fatalf("NewEmbeddedNode: %v", err)
	}
	t.Cleanup(func() { node.Close() })
	return node
}

// StartMulticast with a regex that matches no real interface is hermetic (no
// socket bound to any actual interface) but exercises the full config->options
// mapping. Live LAN discovery against real interfaces is validated on Umbrel.
func TestEmbeddedStartMulticastNoMatchingInterface(t *testing.T) {
	node := nodeWithMulticastRegex(t, "^nonexistent-iface-999$")
	if err := node.StartMulticast(); err != nil {
		t.Fatalf("StartMulticast: %v", err)
	}
	if err := node.StartMulticast(); err != nil {
		t.Fatalf("StartMulticast not idempotent: %v", err)
	}
}

func TestEmbeddedStartMulticastInvalidRegex(t *testing.T) {
	node := nodeWithMulticastRegex(t, "[invalid(regex")
	if err := node.StartMulticast(); err == nil {
		t.Error("StartMulticast accepted an invalid regex")
	}
}

func TestEmbeddedStartMulticastZeroValueGuarded(t *testing.T) {
	var n EmbeddedNode
	if err := n.StartMulticast(); err == nil {
		t.Error("zero-value StartMulticast should error")
	}
}

// A zero-value node (no core) returns the guard error rather than panicking.
func TestEmbeddedZeroValueGuarded(t *testing.T) {
	var n EmbeddedNode
	if _, err := n.Self(); err == nil {
		t.Error("zero-value Self should error")
	}
	if err := n.AddPeer("tls://x:9001"); err == nil {
		t.Error("zero-value AddPeer should error")
	}
}
