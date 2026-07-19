// Package ipv4block blocks this node's own IPv4 traffic by default (a
// leak-prevention kill switch, since Yggdrasil's overlay is IPv6-only — any
// IPv4 traffic bypasses the mesh entirely) and, symmetrically, ensures this
// node never forwards IPv4 traffic while acting as an exit gateway for other
// members, unless each side is explicitly authorized.
//
// Both mechanisms are tied to the lifecycle of the existing feature they
// guard: the gateway block only matters while internal/exitnode's gateway is
// enabled; the kill switch only matters while internal/exitnode's client-exit
// is active. Neither is always-on.
//
// The one hazard this package exists to avoid: Yggdrasil peer connections
// themselves can ride over an IPv4 underlay (a peering URI can be
// "tls://1.2.3.4:9001"). The kill switch's block must allow-list active
// peers' live underlay addresses or it would sever the node's own mesh
// connectivity — see peerlist.go.
//
// Same architecture as internal/exitnode and internal/firewall: pure
// rule-construction here, a platform layer (platform_linux.go /
// platform_stub.go) injected via package-level vars in ipv4block.go so the
// orchestration is testable with a fake.
package ipv4block

// GatewayRuleSet is the complete intended state for the gateway-side
// defensive block: an interface-agnostic drop-everything IPv4 forward chain.
// It carries no data beyond "installed or not" — unlike exitnode's gateway
// rules, this is never scoped to specific sources, since no legitimate IPv4
// forwarding path is expected to exist at all.
type GatewayRuleSet struct {
	// Blocked is always true for a GatewayRuleSet that should be applied; the
	// type exists so BuildGatewayRules has a stable, documented return shape
	// to unit-test against, mirroring exitnode.BuildExitRules's style.
	Blocked bool
}

// BuildGatewayRules returns the (trivial, parameter-less) gateway block
// ruleset. It exists — rather than callers just passing a bare bool — so the
// platform layer's Apply/Remove signatures mirror exitnode/firewall's
// BuildXRules-in, RuleSet-out convention exactly.
func BuildGatewayRules() GatewayRuleSet {
	return GatewayRuleSet{Blocked: true}
}

// KillSwitchRuleKind enumerates the ordered client-side output rules.
type KillSwitchRuleKind int

const (
	KillSwitchEstablished KillSwitchRuleKind = iota // ct state established,related -> accept
	KillSwitchLoopback                              // oif lo -> accept
	KillSwitchAllowPeer                             // ip daddr <Peer> -> accept
	KillSwitchAllowDHCP                             // udp dport {67,68} -> accept
	KillSwitchDrop                                  // terminal: drop
)

// KillSwitchRule is one ordered client-side output rule.
type KillSwitchRule struct {
	Kind KillSwitchRuleKind
	Peer PeerAddr // set only for KillSwitchAllowPeer
}

// KillSwitchRuleSet is the complete intended client-side kill-switch state.
type KillSwitchRuleSet struct {
	Peers []PeerAddr
	Rules []KillSwitchRule
}

// BuildKillSwitchRules computes the ordered rule set: established/related,
// loopback, one allow rule per allow-listed peer (deduplicated and in a
// stable order so repeated calls with the same peers are idempotent and
// testable), a DHCP allowance, then a terminal drop.
func BuildKillSwitchRules(peers []PeerAddr) KillSwitchRuleSet {
	deduped := dedupePeers(peers)
	rules := make([]KillSwitchRule, 0, len(deduped)+3)
	rules = append(rules, KillSwitchRule{Kind: KillSwitchEstablished})
	rules = append(rules, KillSwitchRule{Kind: KillSwitchLoopback})
	for _, p := range deduped {
		rules = append(rules, KillSwitchRule{Kind: KillSwitchAllowPeer, Peer: p})
	}
	rules = append(rules, KillSwitchRule{Kind: KillSwitchAllowDHCP})
	rules = append(rules, KillSwitchRule{Kind: KillSwitchDrop})
	return KillSwitchRuleSet{Peers: deduped, Rules: rules}
}

// dedupePeers removes duplicate IPs (by string form), preserving first-seen
// order, so BuildKillSwitchRules is stable/idempotent regardless of how many
// times a given peer address appears in the input (e.g. once per configured
// peer URI that happens to resolve to the same underlay IP).
func dedupePeers(peers []PeerAddr) []PeerAddr {
	seen := make(map[string]struct{}, len(peers))
	out := make([]PeerAddr, 0, len(peers))
	for _, p := range peers {
		key := p.IP.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}
