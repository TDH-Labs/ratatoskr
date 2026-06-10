#!/usr/bin/env python3
"""
Membership enforcement firewall for Ratatoskr.

When a node enforces its network membership, this installs a default-deny
policy on the Yggdrasil interface that accepts traffic only from member
addresses (plus established/return traffic, ICMPv6 for IPv6 health, and the
Commander port so join requests and roster syncs still work).

This is the layer that makes "membership" actually mean something: regardless
of how a non-member reaches you over the public mesh, their packets are dropped
at your interface. It takes effect immediately and does not require a node
restart (unlike config-level peering locks).

Requires the container to run with host networking + NET_ADMIN.
"""

import os
import subprocess

IFNAME = os.environ.get('YGGDRASIL_IFNAME', 'ygg0')
CHAIN = 'YGG-MEMBERS'


class FirewallError(Exception):
    """Raised when firewall operations fail."""


def _ip6(args, check=True):
    try:
        return subprocess.run(
            ['ip6tables'] + args,
            capture_output=True, text=True, timeout=10, check=check,
        )
    except FileNotFoundError:
        raise FirewallError('ip6tables not found in container')
    except subprocess.TimeoutExpired:
        raise FirewallError('ip6tables timed out')
    except subprocess.CalledProcessError as e:
        raise FirewallError(f"ip6tables failed: {e.stderr.strip() or e}")


def _chain_exists():
    return _ip6(['-L', CHAIN, '-n'], check=False).returncode == 0


def _jump_present():
    return _ip6(['-C', 'INPUT', '-i', IFNAME, '-j', CHAIN], check=False).returncode == 0


def apply(member_addresses, commander_port):
    """
    (Re)build the membership chain to allow only the given member addresses.

    Idempotent: safe to call on every roster change. The owner's own address
    should be included in ``member_addresses`` so it never locks itself out.
    """
    if not _chain_exists():
        _ip6(['-N', CHAIN])
    _ip6(['-F', CHAIN])

    # Return traffic for connections this node initiated.
    _ip6(['-A', CHAIN, '-m', 'state', '--state', 'RELATED,ESTABLISHED', '-j', 'ACCEPT'])
    # ICMPv6 keeps IPv6 healthy (PMTUD, ping reachability checks).
    _ip6(['-A', CHAIN, '-p', 'ipv6-icmp', '-j', 'ACCEPT'])
    # Coordination plane: join requests + signed roster sync must always work.
    _ip6(['-A', CHAIN, '-p', 'tcp', '--dport', str(commander_port), '-j', 'ACCEPT'])
    # Members.
    for addr in member_addresses:
        _ip6(['-A', CHAIN, '-s', addr, '-j', 'ACCEPT'])
    # Everyone else on the public mesh is dropped.
    _ip6(['-A', CHAIN, '-j', 'DROP'])

    if not _jump_present():
        _ip6(['-I', 'INPUT', '-i', IFNAME, '-j', CHAIN])


def clear():
    """Remove enforcement entirely (escape hatch / disable)."""
    if _jump_present():
        _ip6(['-D', 'INPUT', '-i', IFNAME, '-j', CHAIN])
    if _chain_exists():
        _ip6(['-F', CHAIN])
        _ip6(['-X', CHAIN])


def status():
    """Report whether enforcement is currently active. Never raises."""
    try:
        return {
            'enforced': _jump_present(),
            'interface': IFNAME,
            'chain': CHAIN,
        }
    except FirewallError:
        return {'enforced': False, 'interface': IFNAME, 'chain': CHAIN}
