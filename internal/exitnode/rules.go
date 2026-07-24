// Package exitnode manages this node as an IPv6 exit gateway (host-side NAT +
// forwarding for mesh traffic) and the client side (routing this node's traffic
// through a remote exit node). Yggdrasil dropped TunnelRouting in v0.4, so this
// is done at the host networking layer.
//
// The Python backend shells out to ip6tables and `ip -6 route`; this port drives
// nftables and netlink directly (no subprocess), so the live application is
// Linux-only (platform_linux.go) with a stub elsewhere (platform_stub.go). The
// rule/route model and the enable/disable state machine are pure and
// platform-neutral, so idempotency and member-scoping are unit-tested
// everywhere; the platform layer is injected (see exitnode.go) so the
// orchestration is testable with a fake.
package exitnode

import (
	"net"
	"os"
	"strconv"
)

const (
	// YggPrefix is the Yggdrasil address range; the default exit source set.
	YggPrefix = "0200::/7"
	// Tag identifies our nftables objects so they're removable.
	Tag = "ygg-commander-exit"
	// AdvertisedPrefix is informational — the full-tunnel route is configured
	// on client nodes, not here.
	AdvertisedPrefix = "::/0 (configure on client nodes)"
)

// ExitRuleKind enumerates the host-side gateway rules.
type ExitRuleKind int

const (
	RuleMasquerade    ExitRuleKind = iota // nat: -s src ! -o ygg0 -> masquerade
	RuleForwardIn                         // forward: -i ygg0 -s src -> accept
	RuleForwardReturn                     // forward: -o ygg0 established,related -> accept
	RuleForwardDrop                       // forward: -i ygg0 -> drop (terminal)
)

// ExitRule is one host-side gateway rule.
type ExitRule struct {
	Kind   ExitRuleKind
	Source string // set for RuleMasquerade / RuleForwardIn
}

// ExitRuleSet is the complete intended host-side gateway state.
type ExitRuleSet struct {
	IfName  string
	Sources []string
	Rules   []ExitRule
}

// defaultSources returns the requested sources, or the whole mesh if none.
func defaultSources(sources []string) []string {
	if len(sources) == 0 {
		return []string{YggPrefix}
	}
	return sources
}

// BuildExitRules computes the gateway rule set in the Python backend's order:
// for each allowed source a masquerade + a forward-in accept, then a single
// forward-return accept for established/related traffic back to the mesh, then
// a terminal drop for anything else arriving over the mesh interface.
//
// That trailing drop is what makes member-scoping actually *enforced*. Without
// it the forward chain only ever appended accepts and defaulted to accept, so a
// non-member's transit traffic was still forwarded — scoping relied entirely on
// such traffic not being masqueraded (thus having no return path to the
// internet), which does nothing to stop mesh-to-mesh or same-host-interface
// forwarding. Status reported scoped_to_members: true for a gateway that did
// not, in fact, refuse non-members.
//
// The drop is deliberately matched on iifname == the mesh interface rather than
// expressed as a chain policy: this is a base chain on the FORWARD hook, so a
// drop *policy* would apply to every forwarded packet on the host (Docker
// bridges, other VMs, unrelated routing), not just mesh ingress. Matching the
// input interface keeps the blast radius to traffic we actually own.
func BuildExitRules(ifname string, sources []string) ExitRuleSet {
	if ifname == "" {
		ifname = DefaultIfName
	}
	sources = defaultSources(sources)
	rules := make([]ExitRule, 0, len(sources)*2+2)
	for _, s := range sources {
		rules = append(rules,
			ExitRule{Kind: RuleMasquerade, Source: s},
			ExitRule{Kind: RuleForwardIn, Source: s},
		)
	}
	rules = append(rules, ExitRule{Kind: RuleForwardReturn}, ExitRule{Kind: RuleForwardDrop})
	return ExitRuleSet{IfName: ifname, Sources: sources, Rules: rules}
}

// validateClientPrefix rejects a client-exit prefix that isn't a well-formed
// IPv6 CIDR. ::/0 (full tunnel) is allowed — it's a supported feature — but it
// does replace the host's existing IPv6 default route while active; ClearExitNode
// removes only the exact route this node installed, so a pre-existing default
// route is no longer collateral damage on teardown.
func validateClientPrefix(prefix string) error {
	ip, ipnet, err := net.ParseCIDR(prefix)
	if err != nil {
		return &Error{"Invalid prefix " + strconv.Quote(prefix) + ": must be an IPv6 CIDR like ::/0"}
	}
	if ip.To4() != nil || ipnet.IP.To4() != nil {
		return &Error{"Invalid prefix " + strconv.Quote(prefix) + ": this is an IPv6-only exit (no NAT64/IPv4 egress)"}
	}
	return nil
}

// ScopedToMembers reports whether enforcement has narrowed the gateway to
// specific member addresses (vs. the whole mesh).
func ScopedToMembers(sources []string) bool {
	sources = defaultSources(sources)
	return !(len(sources) == 1 && sources[0] == YggPrefix)
}

const DefaultIfName = "ygg0"

// IfName is the Yggdrasil interface (YGGDRASIL_IFNAME or ygg0).
func IfName() string {
	if v := os.Getenv("YGGDRASIL_IFNAME"); v != "" {
		return v
	}
	return DefaultIfName
}
