package ipv4block

import (
	"path/filepath"
	"testing"
)

// fakePlatform lets tests exercise the orchestration logic without touching
// real nftables/sysctl state, mirroring how internal/exitnode's own tests fake
// its platform vars.
type fakePlatform struct {
	gatewayBlocked  bool
	forwardingOn    bool
	killSwitchOn    bool
	lastKillSwitch  KillSwitchRuleSet
	applyGatewayErr error
	applyKillErr    error
}

func newFakePlatform(t *testing.T) *fakePlatform {
	t.Helper()
	f := &fakePlatform{forwardingOn: true} // simulate a host where forwarding defaults on
	origApplyGW, origRemoveGW, origPresentGW := applyGatewayBlock, removeGatewayBlock, gatewayBlockPresent
	origSetFwd, origReadFwd := setIPv4Forwarding, readIPv4Forwarding
	origApplyKS, origRemoveKS, origPresentKS := applyKillSwitch, removeKillSwitch, killSwitchPresent

	applyGatewayBlock = func(GatewayRuleSet) error {
		if f.applyGatewayErr != nil {
			return f.applyGatewayErr
		}
		f.gatewayBlocked = true
		return nil
	}
	removeGatewayBlock = func() error { f.gatewayBlocked = false; return nil }
	gatewayBlockPresent = func() bool { return f.gatewayBlocked }
	setIPv4Forwarding = func(on bool) error { f.forwardingOn = on; return nil }
	readIPv4Forwarding = func() bool { return f.forwardingOn }
	applyKillSwitch = func(rs KillSwitchRuleSet) error {
		if f.applyKillErr != nil {
			return f.applyKillErr
		}
		f.killSwitchOn = true
		f.lastKillSwitch = rs
		return nil
	}
	removeKillSwitch = func() error { f.killSwitchOn = false; return nil }
	killSwitchPresent = func() bool { return f.killSwitchOn }

	t.Cleanup(func() {
		applyGatewayBlock, removeGatewayBlock, gatewayBlockPresent = origApplyGW, origRemoveGW, origPresentGW
		setIPv4Forwarding, readIPv4Forwarding = origSetFwd, origReadFwd
		applyKillSwitch, removeKillSwitch, killSwitchPresent = origApplyKS, origRemoveKS, origPresentKS
	})
	return f
}

func tempState(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "commander-state.json")
}

// --- Gateway side ---

func TestEnsureGatewayBlockedDefaultBlocksAndTurnsForwardingOff(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)

	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatalf("EnsureGatewayBlocked: %v", err)
	}
	if !f.gatewayBlocked {
		t.Error("gateway block should be installed by default (unauthorized)")
	}
	if f.forwardingOn {
		t.Error("IPv4 forwarding sysctl should be turned off by default")
	}
}

func TestEnsureGatewayBlockedSkippedWhenAuthorized(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	writeState(path, map[string]any{stateGatewayAuthorized: true})

	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatalf("EnsureGatewayBlocked: %v", err)
	}
	if f.gatewayBlocked {
		t.Error("gateway block should NOT be installed when authorized")
	}
	if !f.forwardingOn {
		t.Error("forwarding should be left on when gateway IPv4 is authorized")
	}
}

func TestSetGatewayAuthorizedReconcilesImmediatelyWhileEnabled(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)

	// Starts blocked (default unauthorized), gateway currently enabled.
	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatal(err)
	}
	if !f.gatewayBlocked {
		t.Fatal("precondition: expected blocked")
	}

	// Authorizing while the gateway is enabled must lift the block immediately.
	status, err := SetGatewayAuthorized(path, true, true)
	if err != nil {
		t.Fatalf("SetGatewayAuthorized: %v", err)
	}
	if f.gatewayBlocked {
		t.Error("block should be lifted immediately after authorizing")
	}
	if status["authorized"] != true || status["blocked"] != false {
		t.Errorf("status = %v", status)
	}
}

func TestSetGatewayAuthorizedDoesNotTouchLiveStateWhenGatewayDisabled(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)

	// Gateway not currently enabled — flipping the flag shouldn't apply/remove
	// anything live (nothing to reconcile).
	if _, err := SetGatewayAuthorized(path, false, false); err != nil {
		t.Fatal(err)
	}
	if f.gatewayBlocked {
		t.Error("no live change expected when gateway isn't enabled")
	}
}

func TestGatewayStatusRoundTrip(t *testing.T) {
	newFakePlatform(t)
	path := tempState(t)
	s := GatewayStatus(path)
	for _, k := range []string{"authorized", "blocked", "forwarding"} {
		if _, ok := s[k]; !ok {
			t.Errorf("GatewayStatus missing key %q", k)
		}
	}
	if s["authorized"] != false {
		t.Errorf("default authorized = %v, want false", s["authorized"])
	}
}

// --- Client side ---

func TestEnsureClientKillSwitchDefaultBlocksWithPeerAllowlist(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	peers := []PeerAddr{peerAddr(t, "203.0.113.9")}

	if err := EnsureClientKillSwitch(path, peers); err != nil {
		t.Fatalf("EnsureClientKillSwitch: %v", err)
	}
	if !f.killSwitchOn {
		t.Error("kill switch should be installed by default (unauthorized)")
	}
	if len(f.lastKillSwitch.Peers) != 1 || f.lastKillSwitch.Peers[0].IP.String() != "203.0.113.9" {
		t.Errorf("applied ruleset peers = %v", f.lastKillSwitch.Peers)
	}
}

func TestEnsureClientKillSwitchSkippedWhenAuthorized(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	writeState(path, map[string]any{stateClientAuthorized: true})

	if err := EnsureClientKillSwitch(path, nil); err != nil {
		t.Fatalf("EnsureClientKillSwitch: %v", err)
	}
	if f.killSwitchOn {
		t.Error("kill switch should NOT be installed when client IPv4 is authorized")
	}
}

func TestRefreshClientAllowlistNoOpWhenNotActive(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)

	if err := RefreshClientAllowlist(path, []PeerAddr{peerAddr(t, "203.0.113.9")}); err != nil {
		t.Fatalf("RefreshClientAllowlist: %v", err)
	}
	if f.killSwitchOn {
		t.Error("refresh should not activate the kill switch on its own")
	}
}

func TestRefreshClientAllowlistUpdatesWhileActive(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	if err := EnsureClientKillSwitch(path, []PeerAddr{peerAddr(t, "203.0.113.9")}); err != nil {
		t.Fatal(err)
	}

	newPeers := []PeerAddr{peerAddr(t, "203.0.113.9"), peerAddr(t, "198.51.100.1")}
	if err := RefreshClientAllowlist(path, newPeers); err != nil {
		t.Fatalf("RefreshClientAllowlist: %v", err)
	}
	if len(f.lastKillSwitch.Peers) != 2 {
		t.Errorf("expected refreshed allow-list to include the new peer, got %v", f.lastKillSwitch.Peers)
	}
}

func TestRefreshClientAllowlistNoOpWhenAuthorized(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	if err := EnsureClientKillSwitch(path, nil); err != nil {
		t.Fatal(err)
	}
	writeState(path, map[string]any{stateClientAuthorized: true})

	if err := RefreshClientAllowlist(path, []PeerAddr{peerAddr(t, "203.0.113.9")}); err != nil {
		t.Fatalf("RefreshClientAllowlist: %v", err)
	}
	// killSwitchOn is still true from the earlier Ensure call (the fake doesn't
	// auto-remove), but applyKillSwitch must not have been called again with a
	// peer now that authorized=true — verified indirectly: lastKillSwitch still
	// reflects the original (empty) call, not the new peer.
	if len(f.lastKillSwitch.Peers) != 0 {
		t.Errorf("authorized state must prevent re-applying the allow-list, got %v", f.lastKillSwitch.Peers)
	}
}

func TestSetClientAuthorizedReconcilesImmediatelyWhileActive(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	if err := EnsureClientKillSwitch(path, nil); err != nil {
		t.Fatal(err)
	}
	if !f.killSwitchOn {
		t.Fatal("precondition: expected kill switch on")
	}

	status, err := SetClientAuthorized(path, true, true, nil, nil)
	if err != nil {
		t.Fatalf("SetClientAuthorized: %v", err)
	}
	if f.killSwitchOn {
		t.Error("kill switch should be lifted immediately after authorizing")
	}
	if status["authorized"] != true || status["blocked"] != false {
		t.Errorf("status = %v", status)
	}
}

func TestClientStatusReportsUnresolvedHosts(t *testing.T) {
	newFakePlatform(t)
	path := tempState(t)
	s := ClientStatus(path, nil, []string{"peer.example.com"})
	got, ok := s["unresolved_peer_hosts"].([]string)
	if !ok || len(got) != 1 || got[0] != "peer.example.com" {
		t.Errorf("unresolved_peer_hosts = %v", s["unresolved_peer_hosts"])
	}
}

// Regression: Teardown* must be a safe no-op when nothing is installed, even
// on a platform where the removal primitive itself would error (e.g. the
// real, unsupported-on-non-Linux stub) — presence checks never error, so
// Teardown must consult them first rather than calling remove unconditionally.
func TestTeardownGatewayBlockNoOpWhenAbsent(t *testing.T) {
	newFakePlatform(t)
	path := tempState(t)
	if err := TeardownGatewayBlock(path); err != nil {
		t.Errorf("TeardownGatewayBlock on an absent block should be a no-op, got: %v", err)
	}
}

func TestTeardownGatewayBlockRemovesWhenPresent(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	if err := EnsureGatewayBlocked(path); err != nil {
		t.Fatal(err)
	}
	if err := TeardownGatewayBlock(path); err != nil {
		t.Fatalf("TeardownGatewayBlock: %v", err)
	}
	if f.gatewayBlocked {
		t.Error("block should be removed")
	}
}

func TestTeardownClientKillSwitchNoOpWhenAbsent(t *testing.T) {
	newFakePlatform(t)
	path := tempState(t)
	if err := TeardownClientKillSwitch(path); err != nil {
		t.Errorf("TeardownClientKillSwitch on an absent switch should be a no-op, got: %v", err)
	}
}

func TestTeardownClientKillSwitchRemovesWhenPresent(t *testing.T) {
	f := newFakePlatform(t)
	path := tempState(t)
	if err := EnsureClientKillSwitch(path, nil); err != nil {
		t.Fatal(err)
	}
	if err := TeardownClientKillSwitch(path); err != nil {
		t.Fatalf("TeardownClientKillSwitch: %v", err)
	}
	if f.killSwitchOn {
		t.Error("kill switch should be removed")
	}
}

func TestApplyGatewayBlockErrorPropagates(t *testing.T) {
	f := newFakePlatform(t)
	f.applyGatewayErr = ErrUnsupported
	path := tempState(t)

	if err := EnsureGatewayBlocked(path); err == nil {
		t.Error("expected the platform error to propagate")
	}
}

func TestApplyKillSwitchErrorPropagates(t *testing.T) {
	f := newFakePlatform(t)
	f.applyKillErr = ErrUnsupported
	path := tempState(t)

	if err := EnsureClientKillSwitch(path, nil); err == nil {
		t.Error("expected the platform error to propagate")
	}
}
