//go:build linux && integration

package exitnode

import (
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

// TestLiveEnableDisable exercises the real sysctl write + nftables NAT install.
func TestLiveEnableDisable(t *testing.T) {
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
	// Give it an on-link prefix so the gateway is reachable.
	addr, _ := netlink.ParseAddr("200::1/64")
	if err := netlink.AddrAdd(dummy, addr); err != nil {
		t.Fatalf("addr add: %v", err)
	}
	t.Setenv("YGGDRASIL_IFNAME", "ygg0")

	path := filepath.Join(t.TempDir(), "commander-state.json")
	st, err := UseExitNode(path, "200::9", "300::/64", nil)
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
