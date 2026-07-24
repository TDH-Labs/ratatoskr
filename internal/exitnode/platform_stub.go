//go:build !linux

package exitnode

// On non-Linux hosts there is no sysctl forwarding / nftables / netlink routing,
// so the platform layer is a no-op reporting unsupported. The pure rule/route
// model and the enable/disable state machine are still exercised by tests, which
// inject fakes over these vars.

func platformSetForwarding(ifname string, on bool) error { return ErrUnsupported }

func platformReadForwarding(ifname string) bool { return false }

func platformApplyExitRules(ExitRuleSet) error { return ErrUnsupported }

func platformRemoveExitRules(ExitRuleSet) error { return ErrUnsupported }

func platformExitRulesPresent(ExitRuleSet) bool { return false }

func platformAddClientRoute(prefix, address, ifname string) error { return ErrUnsupported }

func platformDelClientRoute(prefix, address, ifname string) error { return ErrUnsupported }

func platformClientRouteActive(prefix, address string) bool { return false }
