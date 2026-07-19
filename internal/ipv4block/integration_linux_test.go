//go:build linux && integration

// Live validation for ipv4block's real nftables/sysctl layer. Excluded from
// the standing gate; run on a real Linux host with NET_ADMIN, e.g.:
//
//	go test -tags integration -run TestLive ./internal/ipv4block/
package ipv4block

import (
	"crypto/rand"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/nftables"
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

	ruleset := dumpRuleset(t)
	if !strings.Contains(ruleset, peer.IP.String()) {
		// nft list ruleset renders raw IPs in dotted form only via `nft`
		// itself; the Go library's own dump may show hex — so also accept the
		// hex encoding of the 4 octets as a fallback match.
		hexOctet := func(b byte) string { return string("0123456789abcdef"[b>>4]) + string("0123456789abcdef"[b&0xf]) }
		ip4 := peer.IP.To4()
		hex := hexOctet(ip4[0]) + hexOctet(ip4[1]) + hexOctet(ip4[2]) + hexOctet(ip4[3])
		if !strings.Contains(strings.ToLower(ruleset), hex) {
			t.Errorf("installed ruleset does not appear to reference peer %s:\n%s", peer.IP, ruleset)
		}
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

// dumpRuleset shells out to `nft list ruleset` for a human-diffable dump used
// only as a debugging/assertion aid — the nftables Go library itself doesn't
// expose a formatted-rule dump, only structured Rule objects.
func dumpRuleset(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("nft", "list", "ruleset").Output()
	if err != nil {
		t.Logf("nft list ruleset unavailable (%v) — skipping ruleset content check", err)
		return ""
	}
	return string(out)
}
