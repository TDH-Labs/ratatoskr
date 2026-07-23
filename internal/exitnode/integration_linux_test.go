//go:build linux && integration

package exitnode

import (
	"net"

	"github.com/google/nftables/expr"
	"path/filepath"
	"testing"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"
)

func exitTablePresent(t *testing.T) bool {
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
		if tbl.Name == exitTable && tbl.Family == nftables.TableFamilyIPv6 {
			return true
		}
	}
	return false
}

// setupDummyYgg0 creates a dummy interface standing in for ygg0, with an
// IPv6 address so the kernel actually creates its per-interface
// conf/<ifname>/forwarding proc entry (Enable/Disable now target that path,
// not the always-present conf/all/forwarding — in production the entry
// exists because the real Yggdrasil daemon creates ygg0 before this code
// ever runs, so tests need to recreate that precondition explicitly).
func setupDummyYgg0(t *testing.T) {
	t.Helper()
	la := netlink.NewLinkAttrs()
	la.Name = "ygg0"
	dummy := &netlink.Dummy{LinkAttrs: la}
	if err := netlink.LinkAdd(dummy); err != nil {
		t.Fatalf("create dummy ygg0: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(dummy) })
	if err := netlink.LinkSetUp(dummy); err != nil {
		t.Fatalf("link up: %v", err)
	}
	addr, _ := netlink.ParseAddr("200::1/64")
	if err := netlink.AddrAdd(dummy, addr); err != nil {
		t.Fatalf("addr add: %v", err)
	}
	t.Setenv("YGGDRASIL_IFNAME", "ygg0")
}

// TestLiveEnableDisable exercises the real sysctl write + nftables NAT install.
func TestLiveEnableDisable(t *testing.T) {
	setupDummyYgg0(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")
	t.Cleanup(func() { _, _ = Disable(path) })

	st, err := Enable(path, nil)
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if st["forwarding"] != true {
		t.Error("IPv6 forwarding should be enabled")
	}
	if st["enabled"] != true {
		t.Error("exit rules should be present after Enable")
	}
	if !exitTablePresent(t) {
		t.Error("nftables exit table absent after Enable")
	}

	st, err = Disable(path)
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st["enabled"] != false {
		t.Error("exit rules should be gone after Disable")
	}
	if exitTablePresent(t) {
		t.Error("nftables exit table should be removed after Disable")
	}
}

// TestLiveClientRoute exercises real netlink route install/remove over a dummy
// interface standing in for ygg0.
func TestLiveClientRoute(t *testing.T) {
	setupDummyYgg0(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")
	st, err := UseExitNode(path, "200::9", "300::/64")
	if err != nil {
		t.Fatalf("UseExitNode: %v", err)
	}
	if st["enabled"] != true {
		t.Error("client route should be active after UseExitNode")
	}

	st, err = ClearExitNode(path)
	if err != nil {
		t.Fatalf("ClearExitNode: %v", err)
	}
	if st["enabled"] != false {
		t.Error("client route should be gone after ClearExitNode")
	}
}

// TestLiveClientRouteRejectsNonMeshGateway is a regression test for a
// pen-test finding: the client-side route gateway was validated only as a
// parseable IP, so a caller could install a default route toward an
// arbitrary IPv6 address — not necessarily a mesh peer. The check happens
// before the netlink call, so this doesn't even need a real interface to
// confirm the reject case; the accept case reuses TestLiveClientRoute's
// dummy ygg0 setup pattern to prove a real mesh address still installs.
func TestLiveClientRouteRejectsNonMeshGateway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commander-state.json")
	if _, err := UseExitNode(path, "2001:db8::1", "300::/64"); err == nil {
		t.Error("UseExitNode with a non-mesh gateway should be rejected")
	}
}

// TestLiveForwardChainHasTerminalDrop proves the member-scoping drop actually
// reaches the kernel. Before it existed, the forward chain only ever appended
// accepts and defaulted to accept, so a non-member's transit traffic was still
// forwarded and "scoped_to_members" overstated what was enforced. A rule set
// that builds fine in Go but is rejected/mistranslated by nftables would look
// identical from the pure unit tests — only a live Flush proves it.
func TestLiveForwardChainHasTerminalDrop(t *testing.T) {
	setupDummyYgg0(t)
	path := filepath.Join(t.TempDir(), "commander-state.json")
	t.Cleanup(func() { _, _ = Disable(path) })

	if _, err := Enable(path, []string{"200::5"}); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	c, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv6, Name: exitTable}
	rules, err := c.GetRules(table, &nftables.Chain{Table: table, Name: "forward"})
	if err != nil {
		t.Fatalf("GetRules(forward): %v", err)
	}
	if len(rules) == 0 {
		t.Fatal("forward chain has no rules after Enable")
	}
	drops := 0
	for _, r := range rules {
		for _, e := range r.Exprs {
			if v, ok := e.(*expr.Verdict); ok && v.Kind == expr.VerdictDrop {
				drops++
			}
		}
	}
	if drops == 0 {
		t.Error("forward chain has no drop rule — member scoping is advisory, not enforced")
	}
}

// TestLiveClearExitNodePreservesForeignRoute is the regression test for the
// route-teardown fix. platformDelClientRoute used to match on destination
// ALONE, so clearing a client-exit removed whatever route currently owned that
// destination — including a pre-existing host route this app never installed
// (for ::/0, the box's real default route, with no way to put it back).
//
// Here a "foreign" route for the same destination but a DIFFERENT gateway is
// installed directly via netlink; ClearExitNode must leave it alone.
func TestLiveClearExitNodePreservesForeignRoute(t *testing.T) {
	setupDummyYgg0(t)
	link, err := netlink.LinkByName("ygg0")
	if err != nil {
		t.Fatalf("LinkByName: %v", err)
	}
	_, dst, err := net.ParseCIDR("300::/64")
	if err != nil {
		t.Fatal(err)
	}
	foreign := &netlink.Route{LinkIndex: link.Attrs().Index, Dst: dst, Gw: net.ParseIP("200::7")}
	if err := netlink.RouteAdd(foreign); err != nil {
		t.Fatalf("install foreign route: %v", err)
	}
	t.Cleanup(func() { _ = netlink.RouteDel(foreign) })

	// State claims we installed a client-exit for the same prefix via a
	// different gateway (200::9) — exactly the collision the old delete hit.
	path := filepath.Join(t.TempDir(), "commander-state.json")
	WriteState(path, map[string]any{
		"client_exit": map[string]any{"address": "200::9", "prefix": "300::/64"},
	})

	if _, err := ClearExitNode(path); err != nil {
		t.Fatalf("ClearExitNode: %v", err)
	}

	routes, err := netlink.RouteList(link, netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("RouteList: %v", err)
	}
	for _, r := range routes {
		if r.Dst != nil && r.Dst.String() == "300::/64" && r.Gw != nil && r.Gw.Equal(net.ParseIP("200::7")) {
			return // survived — correct
		}
	}
	t.Error("ClearExitNode deleted a route it did not install (matched on destination alone)")
}
