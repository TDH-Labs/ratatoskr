//go:build linux && integration

// Live validation for ipv4block's real nftables/sysctl layer. Excluded from
// the standing gate; run on a real Linux host with NET_ADMIN, e.g.:
//
//	go test -tags integration -run TestLive ./internal/ipv4block/
package ipv4block

import (
	"bytes"
	"crypto/rand"
	"net"
	"path/filepath"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
)

func tablePresentLive(t *testing.T, name string, family nftables.TableFamily) bool {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := c.ListTables()
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	for _, tbl := range tables {
		if tbl.Name == name && tbl.Family == family {
			return true
		}
	}
	return false
}

func liveState(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "commander-state.json")
}

func randomIPv4(t *testing.T) net.IP {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	// Keep it in TEST-NET-3 (RFC 5737, 203.0.113.0/24) so it's never a real
	// routable address that could collide with anything on the host.
	return net.IPv4(203, 0, 113, b[3])
}

// TestLiveGatewayBlockInstallsAndRemoves exercises the real nftables
// drop-policy table and the real IPv4-forwarding sysctl.
func TestLiveGatewayBlockInstallsAndRemoves(t *testing.T) {
	path := liveState(t)
	t.Cleanup(func() { _ = TeardownGatewayBlock(path) })

	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatalf("EnsureGatewayBlocked: %v", err)
	}
	if !tablePresentLive(t, gatewayTable, nftables.TableFamilyIPv4) {
		t.Error("gateway block table absent after EnsureGatewayBlocked")
	}
	if platformReadIPv4Forwarding() {
		t.Error("IPv4 forwarding sysctl should read 0 while blocked")
	}

	if err := TeardownGatewayBlock(path); err != nil {
		t.Fatalf("TeardownGatewayBlock: %v", err)
	}
	if tablePresentLive(t, gatewayTable, nftables.TableFamilyIPv4) {
		t.Error("gateway block table should be gone after Teardown")
	}
}

// TestLiveGatewayAuthorizedSkipsBlockAndRestoresForwarding proves authorizing
// gateway IPv4 both removes the block table and turns the sysctl back on.
func TestLiveGatewayAuthorizedSkipsBlockAndRestoresForwarding(t *testing.T) {
	path := liveState(t)
	t.Cleanup(func() { _ = TeardownGatewayBlock(path) })

	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatal(err)
	}
	if _, err := SetGatewayAuthorized(path, true, true); err != nil {
		t.Fatalf("SetGatewayAuthorized: %v", err)
	}
	if tablePresentLive(t, gatewayTable, nftables.TableFamilyIPv4) {
		t.Error("gateway block table should be removed once authorized")
	}
	if !platformReadIPv4Forwarding() {
		t.Error("IPv4 forwarding sysctl should be restored to 1 once authorized")
	}
}

// TestLiveKillSwitchInstallsAndRemoves exercises the real nftables output
// chain with a real (fake, TEST-NET-3) peer address in the allow-list.
func TestLiveKillSwitchInstallsAndRemoves(t *testing.T) {
	path := liveState(t)
	peer := PeerAddr{IP: randomIPv4(t)}
	t.Cleanup(func() { _ = TeardownClientKillSwitch(path) })

	if err := EnsureClientKillSwitch(path, []PeerAddr{peer}); err != nil {
		t.Fatalf("EnsureClientKillSwitch: %v", err)
	}
	if !tablePresentLive(t, killSwitchTable, nftables.TableFamilyIPv4) {
		t.Error("kill switch table absent after EnsureClientKillSwitch")
	}
	if !installedRulesReferencePeer(t, peer) {
		t.Errorf("installed kill-switch rules do not reference peer %s", peer.IP)
	}

	if err := TeardownClientKillSwitch(path); err != nil {
		t.Fatalf("TeardownClientKillSwitch: %v", err)
	}
	if tablePresentLive(t, killSwitchTable, nftables.TableFamilyIPv4) {
		t.Error("kill switch table should be gone after Teardown")
	}
}

// TestLiveKillSwitchAuthorizedSkipsInstall proves authorizing client IPv4
// prevents the kill switch from installing at all.
func TestLiveKillSwitchAuthorizedSkipsInstall(t *testing.T) {
	path := liveState(t)
	writeState(path, map[string]any{stateClientAuthorized: true})
	t.Cleanup(func() { _ = TeardownClientKillSwitch(path) })

	if err := EnsureClientKillSwitch(path, nil); err != nil {
		t.Fatalf("EnsureClientKillSwitch: %v", err)
	}
	if tablePresentLive(t, killSwitchTable, nftables.TableFamilyIPv4) {
		t.Error("kill switch table should not be installed when authorized")
	}
}

// installedRulesReferencePeer reads back the real installed rules via the
// nftables Go library itself (not the `nft` CLI, which isn't guaranteed to be
// installed in every test environment) and checks whether any rule's raw
// expressions contain the peer's 4 IPv4 address bytes as a Cmp comparand —
// the exact shape platformApplyKillSwitch installs for KillSwitchAllowPeer.
func installedRulesReferencePeer(t *testing.T, peer PeerAddr) bool {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: killSwitchTable}
	chain := &nftables.Chain{Name: "output", Table: table}
	rules, err := c.GetRules(table, chain)
	if err != nil {
		t.Fatalf("GetRules: %v", err)
	}
	ip4 := peer.IP.To4()
	for _, r := range rules {
		for _, e := range r.Exprs {
			cmp, ok := e.(*expr.Cmp)
			if ok && bytes.Equal(cmp.Data, []byte(ip4)) {
				return true
			}
		}
	}
	return false
}
