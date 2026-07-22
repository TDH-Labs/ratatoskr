//go:build linux

package firewall

import (
	"encoding/binary"
	"fmt"
	"log"
	"net"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"
)

// platformApply installs the membership rule set as an nftables `inet` table
// driven over netlink (no ip6tables subprocess). It rebuilds the table from
// scratch on every call, so it is idempotent across roster changes.
func platformApply(rs RuleSet) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}

	table := &nftables.Table{Family: nftables.TableFamilyINet, Name: TableName}
	c.AddTable(table)
	c.FlushTable(table) // clean slate

	accept := nftables.ChainPolicyAccept
	inputChain := c.AddChain(&nftables.Chain{
		Name:     "input",
		Table:    table,
		Type:     nftables.ChainTypeFilter,
		Hooknum:  nftables.ChainHookInput,
		Priority: nftables.ChainPriorityFilter,
		Policy:   &accept,
	})
	memChain := c.AddChain(&nftables.Chain{Name: ChainName, Table: table})

	// input: iifname <ygg0> jump YGG-MEMBERS — only mesh-interface traffic is
	// subject to membership filtering; everything else is untouched.
	c.AddRule(&nftables.Rule{
		Table: table,
		Chain: inputChain,
		Exprs: append(iifnameMatch(rs.IfName),
			&expr.Verdict{Kind: expr.VerdictJump, Chain: ChainName}),
	})

	// A rule that fails to translate (e.g. one malformed member address) is
	// skipped rather than aborting the whole apply: previously a single bad
	// entry made platformApply return before Flush, leaving the *previous*
	// nftables state in place uncommitted — including a fresh Revoke's drop
	// rules. Skipping-and-logging means the rest of the roster (and the
	// terminal drop) still lands.
	for _, r := range rs.Rules {
		ex, err := exprsFor(r)
		if err != nil {
			log.Printf("firewall: skipping rule %+v: %v", r, err)
			continue
		}
		c.AddRule(&nftables.Rule{Table: table, Chain: memChain, Exprs: ex})
	}
	return c.Flush()
}

// platformClear deletes our table entirely (removing the jump and member
// chain). Idempotent: a no-op when the table is absent.
func platformClear(string) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	tables, err := c.ListTables()
	if err != nil {
		return err
	}
	for _, t := range tables {
		if t.Name == TableName && t.Family == nftables.TableFamilyINet {
			c.DelTable(t)
			return c.Flush()
		}
	}
	return nil
}

// platformEnforced reports whether our table is currently installed.
func platformEnforced(string) (bool, error) {
	c, err := nftables.New()
	if err != nil {
		return false, err
	}
	tables, err := c.ListTables()
	if err != nil {
		return false, err
	}
	for _, t := range tables {
		if t.Name == TableName && t.Family == nftables.TableFamilyINet {
			return true, nil
		}
	}
	return false, nil
}

func iifnameMatch(ifname string) []expr.Any {
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes(ifname)},
	}
}

// exprsFor translates one high-level Rule into nftables expressions.
func exprsFor(r Rule) ([]expr.Any, error) {
	switch r.Kind {
	case RuleEstablished:
		mask := make([]byte, 4)
		binary.LittleEndian.PutUint32(mask, expr.CtStateBitESTABLISHED|expr.CtStateBitRELATED)
		return []expr.Any{
			&expr.Ct{Register: 1, Key: expr.CtKeySTATE},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: mask, Xor: []byte{0, 0, 0, 0}},
			&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: []byte{0, 0, 0, 0}},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}, nil

	case RuleICMPv6:
		return []expr.Any{
			&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_ICMPV6}},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}, nil

	case RuleCommanderPort:
		port := make([]byte, 2)
		binary.BigEndian.PutUint16(port, uint16(r.Port))
		return []expr.Any{
			&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_TCP}},
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: port},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}, nil

	case RuleAllowSource:
		ip := net.ParseIP(r.Addr)
		if ip == nil || ip.To16() == nil {
			return nil, fmt.Errorf("firewall: invalid member address %q", r.Addr)
		}
		return []expr.Any{
			// IPv6 source address: 16 bytes at offset 8 in the network header.
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 8, Len: 16},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ip.To16()},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}, nil

	case RuleDrop:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictDrop}}, nil
	}
	return nil, fmt.Errorf("firewall: unknown rule kind %d", r.Kind)
}

// ifnameBytes renders an interface name as the NUL-terminated bytes nftables
// compares against meta iifname.
func ifnameBytes(name string) []byte {
	return []byte(name + "\x00")
}
