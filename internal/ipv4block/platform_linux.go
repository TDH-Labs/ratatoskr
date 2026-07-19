//go:build linux

package ipv4block

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"
)

const (
	gatewayTable     = "ratatoskr-ipv4gw"
	killSwitchTable  = "ratatoskr-ipv4killswitch"
	forwardingSysctl = "/proc/sys/net/ipv4/conf/all/forwarding"
)

// -----------------------------------------------------------------------------
// Gateway defensive block: table `ratatoskr-ipv4gw`, chain `forward`, policy
// drop. Deliberately carries no rules — the chain policy alone is the entire
// mechanism, and deliberately interface-agnostic (IPv4 never touches ygg0 at
// all, so this must catch forwarding through ANY interface).
// -----------------------------------------------------------------------------

func platformSetIPv4Forwarding(on bool) error {
	v := []byte("0\n")
	if on {
		v = []byte("1\n")
	}
	if err := os.WriteFile(forwardingSysctl, v, 0o644); err != nil {
		return fmt.Errorf("could not set IPv4 forwarding: %w", err)
	}
	return nil
}

func platformReadIPv4Forwarding() bool {
	data, err := os.ReadFile(forwardingSysctl)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == "1"
}

func platformApplyGatewayBlock(GatewayRuleSet) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: gatewayTable}
	c.AddTable(table)
	c.FlushTable(table)

	drop := nftables.ChainPolicyDrop
	c.AddChain(&nftables.Chain{
		Name: "forward", Table: table,
		Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookForward,
		Priority: nftables.ChainPriorityFilter, Policy: &drop,
	})
	return c.Flush()
}

func platformRemoveGatewayBlock() error {
	return removeTableIfPresent(gatewayTable, nftables.TableFamilyIPv4)
}

func platformGatewayBlockPresent() bool {
	return tablePresent(gatewayTable, nftables.TableFamilyIPv4)
}

// -----------------------------------------------------------------------------
// Client kill switch: table `ratatoskr-ipv4killswitch`, chain `output`,
// policy accept, explicit ordered rules (established/related, loopback,
// per-peer allow, DHCP, terminal drop).
// -----------------------------------------------------------------------------

func platformApplyKillSwitch(rs KillSwitchRuleSet) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: killSwitchTable}
	c.AddTable(table)
	c.FlushTable(table)

	accept := nftables.ChainPolicyAccept
	out := c.AddChain(&nftables.Chain{
		Name: "output", Table: table,
		Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookOutput,
		Priority: nftables.ChainPriorityFilter, Policy: &accept,
	})

	for _, r := range rs.Rules {
		exprSets, err := killSwitchExprsFor(r)
		if err != nil {
			return err
		}
		for _, ex := range exprSets {
			c.AddRule(&nftables.Rule{Table: table, Chain: out, Exprs: ex})
		}
	}
	return c.Flush()
}

func platformRemoveKillSwitch() error {
	return removeTableIfPresent(killSwitchTable, nftables.TableFamilyIPv4)
}

func platformKillSwitchPresent() bool {
	return tablePresent(killSwitchTable, nftables.TableFamilyIPv4)
}

// killSwitchExprsFor translates one high-level KillSwitchRule into the
// nftables expression sets for it — normally one rule, except
// KillSwitchAllowDHCP which expands into two (dest ports 67 and 68), since
// nftables' multi-value port-set matching needs an anonymous set this
// library wraps awkwardly, and two plain rules are simpler and just as fast.
func killSwitchExprsFor(r KillSwitchRule) ([][]expr.Any, error) {
	switch r.Kind {
	case KillSwitchEstablished:
		mask := make([]byte, 4)
		binary.LittleEndian.PutUint32(mask, expr.CtStateBitESTABLISHED|expr.CtStateBitRELATED)
		return [][]expr.Any{{
			&expr.Ct{Register: 1, Key: expr.CtKeySTATE},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: mask, Xor: []byte{0, 0, 0, 0}},
			&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: []byte{0, 0, 0, 0}},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}}, nil

	case KillSwitchLoopback:
		return [][]expr.Any{{
			&expr.Meta{Key: expr.MetaKeyOIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("lo")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}}, nil

	case KillSwitchAllowPeer:
		ip4 := r.Peer.IP.To4()
		if ip4 == nil {
			return nil, fmt.Errorf("ipv4block: peer %v is not a literal IPv4 address", r.Peer.IP)
		}
		return [][]expr.Any{{
			// IPv4 destination address: 4 bytes at offset 16 in the network header.
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 16, Len: 4},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte(ip4)},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}}, nil

	case KillSwitchAllowDHCP:
		return [][]expr.Any{udpDportAccept(67), udpDportAccept(68)}, nil

	case KillSwitchDrop:
		return [][]expr.Any{{&expr.Verdict{Kind: expr.VerdictDrop}}}, nil
	}
	return nil, fmt.Errorf("ipv4block: unknown kill-switch rule kind %d", r.Kind)
}

func udpDportAccept(port uint16) []expr.Any {
	p := make([]byte, 2)
	binary.BigEndian.PutUint16(p, port)
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_UDP}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: p},
		&expr.Verdict{Kind: expr.VerdictAccept},
	}
}

// -----------------------------------------------------------------------------
// Shared nftables helpers
// -----------------------------------------------------------------------------

func tablePresent(name string, family nftables.TableFamily) bool {
	c, err := nftables.New()
	if err != nil {
		return false
	}
	tables, err := c.ListTables()
	if err != nil {
		return false
	}
	for _, t := range tables {
		if t.Name == name && t.Family == family {
			return true
		}
	}
	return false
}

func removeTableIfPresent(name string, family nftables.TableFamily) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	tables, err := c.ListTables()
	if err != nil {
		return err
	}
	for _, t := range tables {
		if t.Name == name && t.Family == family {
			c.DelTable(t)
			return c.Flush()
		}
	}
	return nil
}

func ifnameBytes(name string) []byte {
	return []byte(name + "\x00")
}
