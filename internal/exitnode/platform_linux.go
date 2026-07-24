//go:build linux

package exitnode

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"os"
	"strings"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"

	"github.com/tdhlabs/ratatoskr/internal/devices"
)

const exitTable = "ratatoskr-exit"

// forwardingSysctl targets the mesh interface specifically (conf/<ifname>/
// forwarding), not conf/all/forwarding — the previous host-wide sysctl meant
// Enable turned on IPv6 forwarding for every interface, and Disable
// unconditionally forced it back to 0 with no regard for whatever the host's
// own setting was before Enable ran.
func forwardingSysctl(ifname string) string {
	return "/proc/sys/net/ipv6/conf/" + ifname + "/forwarding"
}

func platformSetForwarding(ifname string, on bool) error {
	v := []byte("0\n")
	if on {
		v = []byte("1\n")
	}
	if err := os.WriteFile(forwardingSysctl(ifname), v, 0o644); err != nil {
		return fmt.Errorf("could not set IPv6 forwarding: %w", err)
	}
	return nil
}

func platformReadForwarding(ifname string) bool {
	data, err := os.ReadFile(forwardingSysctl(ifname))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == "1"
}

// platformApplyExitRules rebuilds the NAT + forward rules as an nftables ip6
// table, idempotently (the whole table is flushed and rebuilt each call).
func platformApplyExitRules(rs ExitRuleSet) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv6, Name: exitTable}
	c.AddTable(table)
	c.FlushTable(table)

	acceptNAT := nftables.ChainPolicyAccept
	post := c.AddChain(&nftables.Chain{
		Name: "postrouting", Table: table,
		Type: nftables.ChainTypeNAT, Hooknum: nftables.ChainHookPostrouting,
		Priority: nftables.ChainPriorityNATSource, Policy: &acceptNAT,
	})
	acceptFwd := nftables.ChainPolicyAccept
	fwd := c.AddChain(&nftables.Chain{
		Name: "forward", Table: table,
		Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookForward,
		Priority: nftables.ChainPriorityFilter, Policy: &acceptFwd,
	})

	for _, r := range rs.Rules {
		switch r.Kind {
		case RuleMasquerade:
			// An untranslatable source is skipped, not fatal: aborting the whole
			// apply on one malformed roster address meant a single bad entry
			// stopped the gateway from coming up at all. The membership firewall
			// was already fixed to skip-and-log for exactly this reason; this
			// path had been left behind. Skipping is also the safe direction —
			// the source simply doesn't get a masquerade, so it can't exit.
			saddr, err := ip6SaddrMatch(r.Source)
			if err != nil {
				log.Printf("exitnode: skipping masquerade for invalid source %q: %v", r.Source, err)
				continue
			}
			ex := append(saddr, oifnameNeq(rs.IfName)...)
			ex = append(ex, &expr.Masq{})
			c.AddRule(&nftables.Rule{Table: table, Chain: post, Exprs: ex})

		case RuleForwardIn:
			saddr, err := ip6SaddrMatch(r.Source)
			if err != nil {
				log.Printf("exitnode: skipping forward accept for invalid source %q: %v", r.Source, err)
				continue
			}
			ex := append(iifnameEq(rs.IfName), saddr...)
			ex = append(ex, &expr.Verdict{Kind: expr.VerdictAccept})
			c.AddRule(&nftables.Rule{Table: table, Chain: fwd, Exprs: ex})

		case RuleForwardReturn:
			ex := append(oifnameEq(rs.IfName), ctEstablishedRelated()...)
			ex = append(ex, &expr.Verdict{Kind: expr.VerdictAccept})
			c.AddRule(&nftables.Rule{Table: table, Chain: fwd, Exprs: ex})

		case RuleForwardDrop:
			// Terminal: anything still arriving over the mesh interface that no
			// preceding accept matched is not an allowed source. Scoped to
			// iifname (not a chain policy) so unrelated host forwarding is
			// untouched — see BuildExitRules.
			ex := append(iifnameEq(rs.IfName), &expr.Verdict{Kind: expr.VerdictDrop})
			c.AddRule(&nftables.Rule{Table: table, Chain: fwd, Exprs: ex})
		}
	}
	return c.Flush()
}

func platformRemoveExitRules(ExitRuleSet) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	if exitTableExists(c) {
		c.DelTable(&nftables.Table{Family: nftables.TableFamilyIPv6, Name: exitTable})
		return c.Flush()
	}
	return nil
}

func platformExitRulesPresent(ExitRuleSet) bool {
	c, err := nftables.New()
	if err != nil {
		return false
	}
	return exitTableExists(c)
}

func exitTableExists(c *nftables.Conn) bool {
	tables, err := c.ListTables()
	if err != nil {
		return false
	}
	for _, t := range tables {
		if t.Name == exitTable && t.Family == nftables.TableFamilyIPv6 {
			return true
		}
	}
	return false
}

// --- client-side routing via netlink ---

func platformAddClientRoute(prefix, address, ifname string) error {
	_, dst, err := net.ParseCIDR(prefix)
	if err != nil {
		return fmt.Errorf("invalid prefix %q: %w", prefix, err)
	}
	gw := net.ParseIP(address)
	if gw == nil {
		return fmt.Errorf("invalid exit address %q", address)
	}
	// Reject a gateway outside the Yggdrasil mesh range: without this, any
	// caller of UseExitNode (which the HTTP layer now gates, but this is
	// defense-in-depth for e.g. an authenticated-but-malicious admin token)
	// could install a default route toward an arbitrary IPv6 address. Checked
	// before touching netlink so it's the same pure/cheap validation whether
	// or not the interface actually exists.
	if !devices.IsYggAddress(address) {
		return fmt.Errorf("exit gateway %q is not a Yggdrasil mesh address", address)
	}
	link, err := netlink.LinkByName(ifname)
	if err != nil {
		return err
	}
	// RouteReplace is idempotent: it adds or overwrites.
	return netlink.RouteReplace(&netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Gw:        gw,
	})
}

// platformDelClientRoute removes the client-exit route. It matches the full
// route we installed (destination + gateway + link), not the destination alone:
// deleting by Dst removed whatever route currently owned that destination, so
// clearing a ::/0 client-exit would tear out the host's own pre-existing
// default route — one the app never installed and cannot put back.
func platformDelClientRoute(prefix, address, ifname string) error {
	_, dst, err := net.ParseCIDR(prefix)
	if err != nil {
		return fmt.Errorf("invalid prefix %q: %w", prefix, err)
	}
	route := &netlink.Route{Dst: dst}
	if gw := net.ParseIP(address); gw != nil {
		route.Gw = gw
	}
	if link, err := netlink.LinkByName(ifname); err == nil {
		route.LinkIndex = link.Attrs().Index
	}
	err = netlink.RouteDel(route)
	if err != nil && strings.Contains(err.Error(), "no such") {
		return nil // already absent — idempotent
	}
	return err
}

func platformClientRouteActive(prefix, address string) bool {
	_, dst, err := net.ParseCIDR(prefix)
	if err != nil {
		return false
	}
	gw := net.ParseIP(address)
	if gw == nil {
		return false
	}
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V6,
		&netlink.Route{Dst: dst}, netlink.RT_FILTER_DST)
	if err != nil {
		return false
	}
	for _, r := range routes {
		if r.Gw != nil && r.Gw.Equal(gw) {
			return true
		}
	}
	return false
}

// --- nftables expression helpers ---

func ip6SaddrMatch(cidr string) ([]expr.Any, error) {
	network, mask, err := parsePrefix(cidr)
	if err != nil {
		return nil, err
	}
	ex := []expr.Any{
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 8, Len: 16},
	}
	if !isFullMask(mask) {
		ex = append(ex, &expr.Bitwise{
			SourceRegister: 1, DestRegister: 1, Len: 16,
			Mask: mask, Xor: make([]byte, 16),
		})
	}
	ex = append(ex, &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: network})
	return ex, nil
}

// parsePrefix returns the 16-byte network address and 16-byte mask for a CIDR
// or a bare IPv6 address (treated as /128).
func parsePrefix(s string) (network, mask []byte, err error) {
	if _, ipnet, e := net.ParseCIDR(s); e == nil {
		m := ipnet.Mask
		if len(m) != 16 {
			return nil, nil, fmt.Errorf("not an IPv6 prefix: %q", s)
		}
		return ipnet.IP.Mask(m).To16(), []byte(m), nil
	}
	ip := net.ParseIP(s)
	if ip == nil || ip.To16() == nil {
		return nil, nil, fmt.Errorf("invalid source %q", s)
	}
	return ip.To16(), net.CIDRMask(128, 128), nil
}

func isFullMask(mask []byte) bool {
	for _, b := range mask {
		if b != 0xff {
			return false
		}
	}
	return len(mask) > 0
}

func iifnameEq(ifname string) []expr.Any {
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes(ifname)},
	}
}

func oifnameEq(ifname string) []expr.Any {
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyOIFNAME, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes(ifname)},
	}
}

func oifnameNeq(ifname string) []expr.Any {
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyOIFNAME, Register: 1},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: ifnameBytes(ifname)},
	}
}

func ctEstablishedRelated() []expr.Any {
	mask := make([]byte, 4)
	mask[0] = byte(expr.CtStateBitESTABLISHED | expr.CtStateBitRELATED)
	return []expr.Any{
		&expr.Ct{Register: 1, Key: expr.CtKeySTATE},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: mask, Xor: []byte{0, 0, 0, 0}},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: []byte{0, 0, 0, 0}},
	}
}

func ifnameBytes(name string) []byte {
	return bytes.NewBufferString(name + "\x00").Bytes()
}
