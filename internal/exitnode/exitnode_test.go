package exitnode

import (
	"path/filepath"
	"testing"
)

// --- pure rule model ---

func TestBuildExitRulesDefaultMesh(t *testing.T) {
	rs := BuildExitRules("ygg0", nil)
	if len(rs.Sources) != 1 || rs.Sources[0] != YggPrefix {
		t.Fatalf("default sources = %v, want [%s]", rs.Sources, YggPrefix)
	}
	// masquerade, forward-in, forward-return, terminal drop.
	if len(rs.Rules) != 4 {
		t.Fatalf("rule count = %d, want 4", len(rs.Rules))
	}
	if rs.Rules[0].Kind != RuleMasquerade || rs.Rules[1].Kind != RuleForwardIn ||
		rs.Rules[2].Kind != RuleForwardReturn || rs.Rules[3].Kind != RuleForwardDrop {
		t.Errorf("unexpected rule order: %+v", rs.Rules)
	}
	if ScopedToMembers(rs.Sources) {
		t.Error("whole-mesh default should not be scoped to members")
	}
}

func TestBuildExitRulesMemberScoped(t *testing.T) {
	rs := BuildExitRules("ygg0", []string{"200:1::1", "201:2::2"})
	// 2 sources * (masq+forward-in) + forward-return + terminal drop.
	if len(rs.Rules) != 6 {
		t.Fatalf("rule count = %d, want 6", len(rs.Rules))
	}
	// The terminal drop is what makes member-scoping enforced rather than
	// advisory: without it, a non-member's transit traffic was still forwarded.
	if rs.Rules[len(rs.Rules)-1].Kind != RuleForwardDrop {
		t.Error("last rule must be the terminal drop")
	}
	if rs.Rules[len(rs.Rules)-2].Kind != RuleForwardReturn {
		t.Error("forward-return must precede the terminal drop")
	}
	if !ScopedToMembers(rs.Sources) {
		t.Error("specific member sources should be scoped to members")
	}
}

// --- state ---

func TestWriteStatePreservesOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commander-state.json")
	WriteState(path, map[string]any{"exit_node": true})
	WriteState(path, map[string]any{"client_exit": map[string]any{"address": "200:9::9"}})

	s := ReadState(path)
	if s["exit_node"] != true {
		t.Error("exit_node lost when writing client_exit")
	}
	if _, ok := s["client_exit"]; !ok {
		t.Error("client_exit not written")
	}
}

// --- enable/disable orchestration against a fake platform ---

type fakePlatform struct {
	forwarding bool
	applied    ExitRuleSet
	installed  bool
	routes     map[string]string // prefix -> gw address
}

func installFake(t *testing.T) *fakePlatform {
	t.Helper()
	f := &fakePlatform{routes: map[string]string{}}
	o1, o2, o3, o4, o5 := setForwarding, readForwarding, applyExitRules, removeExitRules, exitRulesPresent
	o6, o7, o8 := addClientRoute, delClientRoute, clientRouteActive
	t.Cleanup(func() {
		setForwarding, readForwarding, applyExitRules, removeExitRules, exitRulesPresent = o1, o2, o3, o4, o5
		addClientRoute, delClientRoute, clientRouteActive = o6, o7, o8
	})
	setForwarding = func(ifname string, on bool) error { f.forwarding = on; return nil }
	readForwarding = func(ifname string) bool { return f.forwarding }
	applyExitRules = func(rs ExitRuleSet) error { f.applied = rs; f.installed = true; return nil }
	removeExitRules = func(ExitRuleSet) error { f.installed = false; return nil }
	exitRulesPresent = func(ExitRuleSet) bool { return f.installed }
	addClientRoute = func(prefix, address, _ string) error { f.routes[prefix] = address; return nil }
	delClientRoute = func(prefix, _, _ string) error { delete(f.routes, prefix); return nil }
	clientRouteActive = func(prefix, address string) bool { return f.routes[prefix] == address }
	return f
}

func TestEnableDisableIdempotent(t *testing.T) {
	f := installFake(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")

	st, err := Enable(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.forwarding || !f.installed {
		t.Fatal("Enable should set forwarding and install rules")
	}
	if st["enabled"] != true || st["forwarding"] != true {
		t.Errorf("status after enable = %v", st)
	}
	if ReadState(path)["exit_node"] != true {
		t.Error("exit_node intent not saved")
	}

	// Enable again — still consistent (idempotent).
	if _, err := Enable(path, nil); err != nil {
		t.Fatal(err)
	}
	if !f.forwarding || !f.installed {
		t.Error("second Enable should leave it enabled")
	}

	st, err = Disable(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.forwarding || f.installed {
		t.Error("Disable should clear forwarding and rules")
	}
	if st["enabled"] != false {
		t.Errorf("status after disable = %v", st)
	}
	// Disable again — no error, stays disabled.
	if _, err := Disable(path); err != nil {
		t.Fatal(err)
	}
}

func TestEnableMemberScoping(t *testing.T) {
	f := installFake(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")

	members := []string{"200:aaaa::1", "201:bbbb::2"}
	st, err := Enable(path, members)
	if err != nil {
		t.Fatal(err)
	}
	if st["scoped_to_members"] != true {
		t.Error("status should report scoped_to_members when members are given")
	}
	if len(f.applied.Sources) != 2 {
		t.Errorf("applied sources = %v, want the 2 members", f.applied.Sources)
	}
	// Disable must act on the saved member sources, not the mesh default.
	if _, err := Disable(path); err != nil {
		t.Fatal(err)
	}
	if savedExitIntent(path) {
		t.Error("exit intent should be cleared after disable")
	}
}

func TestClientUseAndClear(t *testing.T) {
	installFake(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")

	if _, err := UseExitNode(path, "", "::/0"); err == nil {
		t.Error("UseExitNode with empty address should error")
	}

	st, err := UseExitNode(path, "200:9999::9", "")
	if err != nil {
		t.Fatal(err)
	}
	if st["enabled"] != true || st["exit_address"] != "200:9999::9" {
		t.Errorf("client status after use = %v", st)
	}
	if st["prefix"] != "::/0" {
		t.Errorf("default prefix should be ::/0, got %v", st["prefix"])
	}

	st, err = ClearExitNode(path)
	if err != nil {
		t.Fatal(err)
	}
	if st["enabled"] != false || st["exit_address"] != nil {
		t.Errorf("client status after clear = %v", st)
	}
}

// TestUseExitNodeRejectsBadPrefix covers the second-pass finding that the
// client-exit prefix was fully caller-controlled and went straight to netlink:
// an IPv4 or malformed CIDR would install a route nothing else expects on an
// IPv6-only product.
func TestUseExitNodeRejectsBadPrefix(t *testing.T) {
	installFake(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")

	for _, bad := range []string{"0.0.0.0/0", "192.168.1.0/24", "not-a-cidr", "::/x"} {
		if _, err := UseExitNode(path, "200:1::1", bad); err == nil {
			t.Errorf("prefix %q: want rejection, got nil error", bad)
		}
	}
	// ::/0 (full tunnel) is a supported feature and must still be accepted.
	if _, err := UseExitNode(path, "200:1::1", "::/0"); err != nil {
		t.Errorf("::/0 should be accepted, got %v", err)
	}
}
