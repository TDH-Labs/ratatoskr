// Package firewall installs a default-deny membership filter on the Yggdrasil
// interface: when enforcement is on, only roster members (plus return traffic,
// ICMPv6, and the Commander coordination port) may reach this node over the
// mesh. The Python backend shells out to ip6tables; this port drives nftables
// over netlink directly (no subprocess), so the live application is Linux-only
// (apply_linux.go) with a stub elsewhere (apply_stub.go).
//
// The desired rule set is computed by BuildRuleSet — pure and platform-neutral,
// so the "what rules do we install" contract is fully unit-tested everywhere,
// while the netlink translation is a thin, faithful mapping of it.
package firewall

import "os"

const (
	// DefaultIfName is the Yggdrasil tunnel interface filtered by enforcement.
	DefaultIfName = "ygg0"
	// TableName / ChainName name the nftables objects we own.
	TableName = "ratatoskr"
	ChainName = "YGG-MEMBERS"
)

// RuleKind is one high-level rule in the membership chain, in install order.
type RuleKind int

const (
	RuleEstablished   RuleKind = iota // RELATED,ESTABLISHED -> accept
	RuleICMPv6                        // ipv6-icmp -> accept
	RuleCommanderPort                 // tcp dport <port> -> accept
	RuleAllowSource                   // ip6 saddr <addr> -> accept
	RuleDrop                          // default -> drop
)

// Rule is one entry of the membership chain.
type Rule struct {
	Kind RuleKind
	Addr string // set for RuleAllowSource
	Port int    // set for RuleCommanderPort
}

// RuleSet is the complete intended state of the membership filter.
type RuleSet struct {
	IfName  string
	Port    int
	Members []string
	Rules   []Rule
}

// BuildRuleSet computes the membership chain for the given members and
// coordination port, in the same order the Python backend builds it: return
// traffic, ICMPv6, the Commander port, one accept per member source address,
// then a terminal drop. The caller is responsible for including this node's own
// address in members so it never locks itself out (see reapplyEnforcement);
// empty/duplicate addresses are dropped defensively.
//
// DELIBERATE: RuleCommanderPort matches the port with NO source restriction, so
// the management port stays reachable from the whole mesh even under
// enforcement. Two pen-test passes have flagged this; it is kept on purpose,
// because scoping it to members would break the thing membership is *for*:
// a device that has not joined yet is by definition not a member, and it has to
// reach POST /api/network/join-request on the owner to ask. There is no way to
// express "this HTTP path only" in an nftables source match.
//
// What compensates is app-layer, and is where any future work belongs:
//   - every state-changing endpoint is behind requireAdmin (loopback, or a mesh
//     address bound to a bearer token), so a non-member can't drive the node;
//   - GET /api/network/roster is gated on roster membership, and GET
//     /api/network withholds member detail from non-members;
//   - GET /api/self and GET /api/invite are admin-gated (node key / public
//     underlay IP);
//   - join-request is bound to the caller's self-certifying source address and
//     both capped and deduped per address.
//
// So the surface a non-member can actually reach on this port is: /api/status
// (liveness only), the non-sensitive shape of /api/network, and join-request.
// If that ever needs to shrink further, the move is to serve join-request on a
// separate port that this rule scopes independently — not to narrow this rule
// and silently break joining.
func BuildRuleSet(ifname string, members []string, commanderPort int) RuleSet {
	if ifname == "" {
		ifname = DefaultIfName
	}
	rules := []Rule{
		{Kind: RuleEstablished},
		{Kind: RuleICMPv6},
		{Kind: RuleCommanderPort, Port: commanderPort},
	}
	seen := map[string]bool{}
	uniq := []string{}
	for _, a := range members {
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		uniq = append(uniq, a)
		rules = append(rules, Rule{Kind: RuleAllowSource, Addr: a})
	}
	rules = append(rules, Rule{Kind: RuleDrop})
	return RuleSet{IfName: ifname, Port: commanderPort, Members: uniq, Rules: rules}
}

// Allows reports whether the rule set has an accept rule for the given source
// address (used to assert the owner is never locked out).
func (rs RuleSet) Allows(addr string) bool {
	for _, r := range rs.Rules {
		if r.Kind == RuleAllowSource && r.Addr == addr {
			return true
		}
	}
	return false
}

// IfName is the interface enforcement filters (YGGDRASIL_IFNAME or ygg0).
func IfName() string {
	if v := os.Getenv("YGGDRASIL_IFNAME"); v != "" {
		return v
	}
	return DefaultIfName
}
