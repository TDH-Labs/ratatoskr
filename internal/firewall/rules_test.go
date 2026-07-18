package firewall

import "testing"

func kinds(rs RuleSet) []RuleKind {
	out := make([]RuleKind, len(rs.Rules))
	for i, r := range rs.Rules {
		out[i] = r.Kind
	}
	return out
}

func TestBuildRuleSetOrder(t *testing.T) {
	rs := BuildRuleSet("ygg0", []string{"200:1::1", "201:2::2"}, 8080)
	want := []RuleKind{
		RuleEstablished, RuleICMPv6, RuleCommanderPort,
		RuleAllowSource, RuleAllowSource, RuleDrop,
	}
	got := kinds(rs)
	if len(got) != len(want) {
		t.Fatalf("rule count = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rule[%d] = %d, want %d", i, got[i], want[i])
		}
	}
	// Default-deny is always last.
	if rs.Rules[len(rs.Rules)-1].Kind != RuleDrop {
		t.Error("rule set must end in DROP")
	}
	// Commander port is carried on the port rule.
	if rs.Rules[2].Port != 8080 {
		t.Errorf("commander port rule = %d, want 8080", rs.Rules[2].Port)
	}
}

func TestOwnerSelfAlwaysAllowed(t *testing.T) {
	self := "200:abcd::1"
	rs := BuildRuleSet("ygg0", []string{self, "201:2::2"}, 8080)
	if !rs.Allows(self) {
		t.Error("owner self-address must have an accept rule")
	}
	// The accept rule must precede the terminal drop.
	dropIdx, selfIdx := -1, -1
	for i, r := range rs.Rules {
		if r.Kind == RuleDrop {
			dropIdx = i
		}
		if r.Kind == RuleAllowSource && r.Addr == self {
			selfIdx = i
		}
	}
	if selfIdx == -1 || dropIdx == -1 || selfIdx > dropIdx {
		t.Errorf("self accept (%d) must come before drop (%d)", selfIdx, dropIdx)
	}
}

func TestBuildRuleSetIdempotent(t *testing.T) {
	a := BuildRuleSet("ygg0", []string{"200:1::1", "201:2::2"}, 8080)
	b := BuildRuleSet("ygg0", []string{"200:1::1", "201:2::2"}, 8080)
	if len(a.Rules) != len(b.Rules) {
		t.Fatal("same inputs produced different rule counts")
	}
	for i := range a.Rules {
		if a.Rules[i] != b.Rules[i] {
			t.Errorf("rule[%d] differs between builds", i)
		}
	}
}

func TestBuildRuleSetDedupAndEmpty(t *testing.T) {
	rs := BuildRuleSet("ygg0", []string{"200:1::1", "", "200:1::1", "201:2::2"}, 8080)
	if len(rs.Members) != 2 {
		t.Errorf("members = %v, want 2 unique non-empty", rs.Members)
	}
	allow := 0
	for _, r := range rs.Rules {
		if r.Kind == RuleAllowSource {
			allow++
		}
	}
	if allow != 2 {
		t.Errorf("allow-source rules = %d, want 2", allow)
	}
}

func TestBuildRuleSetDefaultIfName(t *testing.T) {
	rs := BuildRuleSet("", nil, 8080)
	if rs.IfName != DefaultIfName {
		t.Errorf("ifname = %q, want %q", rs.IfName, DefaultIfName)
	}
	// With no members it's just the three base rules + drop.
	if len(rs.Rules) != 4 {
		t.Errorf("empty roster rule count = %d, want 4", len(rs.Rules))
	}
}

func TestStatusNeverErrorsShape(t *testing.T) {
	// Status must always return the three keys, regardless of platform.
	s := Status()
	for _, k := range []string{"enforced", "interface", "chain"} {
		if _, ok := s[k]; !ok {
			t.Errorf("status missing key %q", k)
		}
	}
	if s["chain"] != ChainName {
		t.Errorf("chain = %v, want %v", s["chain"], ChainName)
	}
}
