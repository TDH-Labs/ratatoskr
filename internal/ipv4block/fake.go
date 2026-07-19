package ipv4block

// PlatformFake is an in-memory stand-in for this package's platform layer,
// exported so packages that call into ipv4block (currently just
// internal/exitnode, whose Enable/Disable/UseExitNode/ClearExitNode call
// Ensure*/Teardown*) can fake it in their own tests — mirroring the pattern
// every platform-backed package in this codebase already uses internally for
// its own vars (see e.g. exitnode_test.go's installFake). A _test.go file
// can't be imported across packages, so this lives in a regular file instead.
type PlatformFake struct {
	GatewayBlocked bool
	Forwarding     bool
	KillSwitchOn   bool
	LastKillSwitch KillSwitchRuleSet
}

// InstallFakePlatform overrides ipv4block's platform functions with an
// in-memory fake and returns it, along with a restore func that puts the real
// (or previously-installed) functions back — call it via t.Cleanup.
func InstallFakePlatform() (fake *PlatformFake, restore func()) {
	f := &PlatformFake{Forwarding: true} // most hosts default to forwarding enabled
	origApplyGW, origRemoveGW, origPresentGW := applyGatewayBlock, removeGatewayBlock, gatewayBlockPresent
	origSetFwd, origReadFwd := setIPv4Forwarding, readIPv4Forwarding
	origApplyKS, origRemoveKS, origPresentKS := applyKillSwitch, removeKillSwitch, killSwitchPresent

	applyGatewayBlock = func(GatewayRuleSet) error { f.GatewayBlocked = true; return nil }
	removeGatewayBlock = func() error { f.GatewayBlocked = false; return nil }
	gatewayBlockPresent = func() bool { return f.GatewayBlocked }
	setIPv4Forwarding = func(on bool) error { f.Forwarding = on; return nil }
	readIPv4Forwarding = func() bool { return f.Forwarding }
	applyKillSwitch = func(rs KillSwitchRuleSet) error {
		f.KillSwitchOn = true
		f.LastKillSwitch = rs
		return nil
	}
	removeKillSwitch = func() error { f.KillSwitchOn = false; return nil }
	killSwitchPresent = func() bool { return f.KillSwitchOn }

	restore = func() {
		applyGatewayBlock, removeGatewayBlock, gatewayBlockPresent = origApplyGW, origRemoveGW, origPresentGW
		setIPv4Forwarding, readIPv4Forwarding = origSetFwd, origReadFwd
		applyKillSwitch, removeKillSwitch, killSwitchPresent = origApplyKS, origRemoveKS, origPresentKS
	}
	return f, restore
}
