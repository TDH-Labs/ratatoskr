package ipv4block

import (
	"net"
	"testing"
)

func TestBuildGatewayRules(t *testing.T) {
	rs := BuildGatewayRules()
	if !rs.Blocked {
		t.Error("BuildGatewayRules() should always report Blocked=true")
	}
}

func killSwitchKinds(rs KillSwitchRuleSet) []KillSwitchRuleKind {
	out := make([]KillSwitchRuleKind, len(rs.Rules))
	for i, r := range rs.Rules {
		out[i] = r.Kind
	}
	return out
}

func peerAddr(t *testing.T, ip string) PeerAddr {
	t.Helper()
	parsed := net.ParseIP(ip)
	if parsed == nil {
		t.Fatalf("bad test IP %q", ip)
	}
	return PeerAddr{IP: parsed, Source: "tls://" + ip + ":9001"}
}

func TestBuildKillSwitchRulesOrder(t *testing.T) {
	peers := []PeerAddr{peerAddr(t, "203.0.113.1"), peerAddr(t, "203.0.113.2")}
	rs := BuildKillSwitchRules(peers)
	want := []KillSwitchRuleKind{
		KillSwitchEstablished, KillSwitchLoopback,
		KillSwitchAllowPeer, KillSwitchAllowPeer,
		KillSwitchAllowDHCP, KillSwitchDrop,
	}
	got := killSwitchKinds(rs)
	if len(got) != len(want) {
		t.Fatalf("rule count = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rule[%d] = %d, want %d", i, got[i], want[i])
		}
	}
	if rs.Rules[len(rs.Rules)-1].Kind != KillSwitchDrop {
		t.Error("kill-switch rule set must end in DROP")
	}
}

// Every peer passed in must produce exactly one allow rule, and the allow
// rule must precede the terminal drop — the structural invariant that keeps
// this feature from severing the node's own mesh connectivity.
func TestBuildKillSwitchRulesPeersAlwaysAllowedBeforeDrop(t *testing.T) {
	peers := []PeerAddr{peerAddr(t, "203.0.113.1"), peerAddr(t, "198.51.100.9")}
	rs := BuildKillSwitchRules(peers)

	dropIdx := -1
	allowedIPs := map[string]int{} // ip -> rule index
	for i, r := range rs.Rules {
		if r.Kind == KillSwitchDrop {
			dropIdx = i
		}
		if r.Kind == KillSwitchAllowPeer {
			allowedIPs[r.Peer.IP.String()] = i
		}
	}
	if dropIdx == -1 {
		t.Fatal("no terminal drop rule found")
	}
	for _, p := range peers {
		idx, ok := allowedIPs[p.IP.String()]
		if !ok {
			t.Errorf("peer %s has no allow rule", p.IP)
			continue
		}
		if idx > dropIdx {
			t.Errorf("peer %s allow rule (idx %d) comes after drop (idx %d)", p.IP, idx, dropIdx)
		}
	}
}

func TestBuildKillSwitchRulesDedupes(t *testing.T) {
	dup := peerAddr(t, "203.0.113.1")
	rs := BuildKillSwitchRules([]PeerAddr{dup, dup, peerAddr(t, "203.0.113.2")})
	allow := 0
	for _, r := range rs.Rules {
		if r.Kind == KillSwitchAllowPeer {
			allow++
		}
	}
	if allow != 2 {
		t.Errorf("allow-peer rules = %d, want 2 (deduped)", allow)
	}
	if len(rs.Peers) != 2 {
		t.Errorf("Peers = %d, want 2 (deduped)", len(rs.Peers))
	}
}

func TestBuildKillSwitchRulesIdempotent(t *testing.T) {
	peers := []PeerAddr{peerAddr(t, "203.0.113.1"), peerAddr(t, "203.0.113.2")}
	a := BuildKillSwitchRules(peers)
	b := BuildKillSwitchRules(peers)
	if len(a.Rules) != len(b.Rules) {
		t.Fatal("same inputs produced different rule counts")
	}
	for i := range a.Rules {
		if a.Rules[i].Kind != b.Rules[i].Kind {
			t.Errorf("rule[%d] kind differs between builds", i)
		}
		if a.Rules[i].Kind == KillSwitchAllowPeer && a.Rules[i].Peer.IP.String() != b.Rules[i].Peer.IP.String() {
			t.Errorf("rule[%d] peer differs between builds", i)
		}
	}
}

func TestBuildKillSwitchRulesEmptyPeers(t *testing.T) {
	rs := BuildKillSwitchRules(nil)
	// established + loopback + dhcp + drop = 4, no allow-peer rules.
	if len(rs.Rules) != 4 {
		t.Errorf("empty-peers rule count = %d, want 4", len(rs.Rules))
	}
	for _, r := range rs.Rules {
		if r.Kind == KillSwitchAllowPeer {
			t.Error("no allow-peer rules expected with empty peer list")
		}
	}
}
