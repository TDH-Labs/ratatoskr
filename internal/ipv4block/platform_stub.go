//go:build !linux

package ipv4block

// On non-Linux hosts there is no nftables/sysctl layer, so these are no-ops
// reporting unsupported (ErrUnsupported lives in ipv4block.go, without a
// build tag, so it's usable from tests regardless of platform — mirroring
// exitnode.ErrUnsupported's placement). The pure rule model and orchestration
// logic are still exercised by tests, which inject fakes over the package
// vars.

func platformApplyGatewayBlock(GatewayRuleSet) error  { return ErrUnsupported }
func platformRemoveGatewayBlock() error               { return ErrUnsupported }
func platformGatewayBlockPresent() bool               { return false }
func platformSetIPv4Forwarding(bool) error            { return ErrUnsupported }
func platformReadIPv4Forwarding() bool                { return false }
func platformApplyKillSwitch(KillSwitchRuleSet) error { return ErrUnsupported }
func platformRemoveKillSwitch() error                 { return ErrUnsupported }
func platformKillSwitchPresent() bool                 { return false }
