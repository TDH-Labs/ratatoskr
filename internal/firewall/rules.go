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
	RuleEstablished RuleKind = iota // RELATED,ESTABLISHED -> accept
	RuleICMPv6                      // ipv6-icmp -> accept
	RuleJoinPort                    // tcp dport <join port> -> accept (open to non-members)
	RuleAllowSource                 // ip6 saddr <addr> -> accept
	RuleDrop                        // default -> drop
)

// Rule is one entry of the membership chain.
type Rule struct {
	Kind RuleKind
	Addr string // set for RuleAllowSource
	Port int    // set for RuleJoinPort
}

// RuleSet is the complete intended state of the membership filter.
type RuleSet struct {
	IfName  string
	Port    int
	Members []string
	Rules   []Rule
}

// BuildRuleSet computes the membership chain for the given members and the
// join-request port: return traffic, ICMPv6, the join port, one accept per
// member source address, then a terminal drop. The caller is responsible for
// including this node's own address in members so it never locks itself out
// (see reapplyEnforcement); empty/duplicate addresses are dropped defensively.
//
// The port rule opens the JOIN-REQUEST listener, not the management listener.
// That is the whole point: two pen-test passes flagged that the management port
// was accepted from any mesh source, so enforcement protected nothing on it —
// a revoked device could still reach the control plane. It couldn't simply be
// scoped to members, because a device that hasn't joined yet is by definition
// not a member and still has to ask; nftables cannot match an HTTP path.
//
// Splitting join-request onto its own listener (config.joinListenAddr) resolves
// that: the one endpoint a stranger legitimately needs gets an open rule here,
// and the management port gets NO rule of its own — members reach it through
// their own RuleAllowSource accept, which admits all traffic from that address,
// and everyone else falls through to the terminal drop.
func BuildRuleSet(ifname string, members []string, joinPort int) RuleSet {
	if ifname == "" {
		ifname = DefaultIfName
	}
	rules := []Rule{
		{Kind: RuleEstablished},
		{Kind: RuleICMPv6},
		{Kind: RuleJoinPort, Port: joinPort},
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
	return RuleSet{IfName: ifname, Port: joinPort, Members: uniq, Rules: rules}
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
