//go:build linux && integration

// Live tests that exercise the real nftables/netlink path. They need a Linux
// kernel with nftables and CAP_NET_ADMIN — run them in a privileged container:
//
//	docker run --rm --privileged -v "$PWD":/src -w /src golang:1.26 \
//	    go test -tags integration ./internal/firewall/ -v
package firewall

import (
	"testing"

	"github.com/google/nftables"
)

// tablePresent authoritatively reports whether our inet table is installed.
func tablePresent(t *testing.T) bool {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := c.ListTables()
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	for _, tbl := range tables {
		if tbl.Name == TableName && tbl.Family == nftables.TableFamilyINet {
			return true
		}
	}
	return false
}

// memberRuleCount returns the number of rules in the membership chain.
func memberRuleCount(t *testing.T) int {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := &nftables.Table{Family: nftables.TableFamilyINet, Name: TableName}
	chain := &nftables.Chain{Name: ChainName, Table: table}
	rules, err := c.GetRules(table, chain)
	if err != nil {
		return 0
	}
	return len(rules)
}

func TestLiveApplyInstallsAndClears(t *testing.T) {
	t.Cleanup(func() { _ = Clear() })

	if err := Apply([]string{"200::1", "201::2"}, 8080); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !tablePresent(t) {
		t.Fatal("membership table absent after Apply")
	}
	// established, icmpv6, commander-port, 2 members, drop = 6
	if n := memberRuleCount(t); n != 6 {
		t.Errorf("membership rule count = %d, want 6", n)
	}
	if Status()["enforced"] != true {
		t.Error("Status.enforced should be true after Apply")
	}

	// Idempotent: re-apply rebuilds to the same rule set, not double.
	if err := Apply([]string{"200::1", "201::2"}, 8080); err != nil {
		t.Fatalf("re-Apply: %v", err)
	}
	if n := memberRuleCount(t); n != 6 {
		t.Errorf("rule count after re-apply = %d, want 6 (not doubled)", n)
	}

	if err := Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if tablePresent(t) {
		t.Error("membership table should be gone after Clear")
	}
	if Status()["enforced"] != false {
		t.Error("Status.enforced should be false after Clear")
	}
	// Clear is idempotent (no error when nothing is installed).
	if err := Clear(); err != nil {
		t.Errorf("second Clear should be a no-op, got %v", err)
	}
}

// TestLiveApplySkipsInvalidAddressInstallsRest is a regression test for a
// pen-test finding: one malformed member address used to make platformApply
// return before Flush, silently leaving the *previous* nftables state in
// place (e.g. a fresh Revoke's drop rules never landing). The fix skips the
// bad entry and still applies/flushes the rest.
func TestLiveApplySkipsInvalidAddressInstallsRest(t *testing.T) {
	t.Cleanup(func() { _ = Clear() })

	if err := Apply([]string{"200::1", "not-an-ip", "201::2"}, 8080); err != nil {
		t.Fatalf("Apply with one bad address should not error, got: %v", err)
	}
	if !tablePresent(t) {
		t.Fatal("membership table absent — the bad address silently blocked the whole apply")
	}
	// established, icmpv6, commander-port, 2 valid members (bad one skipped), drop = 6
	if n := memberRuleCount(t); n != 6 {
		t.Errorf("membership rule count = %d, want 6 (bad address skipped, not blocking)", n)
	}
}
