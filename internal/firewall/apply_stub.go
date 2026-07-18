//go:build !linux

package firewall

// On non-Linux platforms there is no nftables/netlink, so enforcement is a
// no-op that reports unsupported. The pure rule-set logic in rules.go is still
// fully exercised by tests here.

func platformApply(RuleSet) error { return ErrUnsupported }

func platformClear(string) error { return ErrUnsupported }

func platformEnforced(string) (bool, error) { return false, ErrUnsupported }
