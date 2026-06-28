package firewall

import "errors"

// ErrUnsupported is returned by the membership firewall on non-Linux platforms,
// where nftables/netlink is unavailable.
var ErrUnsupported = errors.New("membership firewall requires Linux with nftables")

// Apply (re)builds the membership chain to allow only the given member
// addresses. Idempotent: safe to call on every roster change. Include this
// node's own address in members so it is never locked out.
func Apply(members []string, commanderPort int) error {
	return platformApply(BuildRuleSet(IfName(), members, commanderPort))
}

// Clear removes enforcement entirely (the disable / escape hatch).
func Clear() error {
	return platformClear(IfName())
}

// Status reports whether enforcement is currently active. It never returns an
// error — an unreadable firewall reads as not-enforced — mirroring the Python
// status().
func Status() map[string]any {
	enforced, err := platformEnforced(IfName())
	if err != nil {
		enforced = false
	}
	return map[string]any{
		"enforced":  enforced,
		"interface": IfName(),
		"chain":     ChainName,
	}
}
