#!/usr/bin/env python3
"""
Exit-node (IPv6 gateway) management for Ratatoskr.

Background
----------
Yggdrasil's old ``TunnelRouting`` config block was removed in v0.4, so the
former approach (advertising ``::/0`` in config) no longer does anything. The
modern way to turn a node into an exit gateway is to do it at the host
networking layer: enable IPv6 forwarding and masquerade (NAT) traffic that
arrives over the Yggdrasil interface and is destined for the wider internet.

A peer then uses this node as an exit by routing the destination prefix (for a
full tunnel, ``::/0``) to this node's Yggdrasil address -- that part is
configured on the *client* and is out of scope for this module.

Requirements
------------
The process must run in the host network namespace with the NET_ADMIN (and
NET_RAW) capabilities so it can see the Yggdrasil ``tun`` interface and edit
ip6tables. The docker-compose service is configured accordingly.

Scope / caveats
---------------
* IPv6 only. Yggdrasil is an IPv6 overlay; exiting to the IPv4 internet would
  require NAT64/CLAT and is intentionally not handled here.
* This changes host firewall/forwarding state. It is best-effort and idempotent,
  tagged with a comment so it can be cleanly removed.
"""

import os
import json
import subprocess

# Yggdrasil node addresses live in 0200::/7.
YGG_PREFIX = '0200::/7'
# Comment tag so our rules are identifiable and removable.
TAG = 'ygg-commander-exit'
IFNAME = os.environ.get('YGGDRASIL_IFNAME', 'ygg0')
FORWARDING_SYSCTL = '/proc/sys/net/ipv6/conf/all/forwarding'
STATE_FILE = os.environ.get('COMMANDER_STATE', '/etc/yggdrasil/commander-state.json')


class ExitNodeError(Exception):
    """Raised when exit-node setup/teardown fails."""


def _ip6tables(args, check=True):
    """Run an ip6tables command. Returns the CompletedProcess."""
    try:
        return subprocess.run(
            ['ip6tables'] + args,
            capture_output=True, text=True, timeout=10, check=check,
        )
    except FileNotFoundError:
        raise ExitNodeError('ip6tables not found in container')
    except subprocess.TimeoutExpired:
        raise ExitNodeError('ip6tables timed out')
    except subprocess.CalledProcessError as e:
        raise ExitNodeError(f"ip6tables failed: {e.stderr.strip() or e}")


def _rule_present(table, spec):
    """True if a rule (spec is the args after -C) already exists."""
    args = []
    if table:
        args += ['-t', table]
    args += ['-C'] + spec
    return _ip6tables(args, check=False).returncode == 0


def _ensure_rule(table, spec):
    """Append a rule unless it already exists (idempotent)."""
    if not _rule_present(table, spec):
        args = (['-t', table] if table else []) + ['-A'] + spec
        _ip6tables(args)


def _remove_rule(table, spec):
    """Delete a rule if present (idempotent)."""
    while _rule_present(table, spec):
        args = (['-t', table] if table else []) + ['-D'] + spec
        _ip6tables(args)


# The rules that make this node a working IPv6 gateway. ``sources`` is the set
# of source prefixes/addresses allowed to use the gateway -- the whole mesh
# (0200::/7) by default, or the member addresses when membership is enforced
# (so strangers on the public mesh can't use you as a free exit via FORWARD).
def _rules(sources=None):
    sources = sources or [YGG_PREFIX]
    comment = ['-m', 'comment', '--comment', TAG]
    rules = []
    for src in sources:
        # NAT: masquerade allowed-source traffic leaving via a non-Yggdrasil iface.
        rules.append(('nat', ['POSTROUTING', '-s', src, '!', '-o', IFNAME] + comment + ['-j', 'MASQUERADE']))
        # Forward allowed traffic coming in from the mesh...
        rules.append((None, ['FORWARD', '-i', IFNAME, '-s', src] + comment + ['-j', 'ACCEPT']))
    # ...and the return traffic back to the mesh.
    rules.append((None, ['FORWARD', '-o', IFNAME, '-m', 'state', '--state', 'RELATED,ESTABLISHED'] + comment + ['-j', 'ACCEPT']))
    return rules


def _set_forwarding(value):
    try:
        with open(FORWARDING_SYSCTL, 'w') as f:
            f.write('1\n' if value else '0\n')
    except OSError as e:
        raise ExitNodeError(f'Could not set IPv6 forwarding ({FORWARDING_SYSCTL}): {e}')


def _read_forwarding():
    try:
        with open(FORWARDING_SYSCTL) as f:
            return f.read().strip() == '1'
    except OSError:
        return False


def _read_state():
    try:
        with open(STATE_FILE) as f:
            return json.load(f)
    except (OSError, json.JSONDecodeError):
        return {}


def _write_state(updates):
    """Merge ``updates`` into the shared state file (preserves other keys)."""
    state = _read_state()
    state.update(updates)
    try:
        with open(STATE_FILE, 'w') as f:
            json.dump(state, f)
    except OSError:
        pass  # state file is a convenience; live rules are the source of truth


def _saved_state():
    return bool(_read_state().get('exit_node', False))


def enable(sources=None):
    """
    Turn this node into an IPv6 exit gateway. Idempotent.

    ``sources`` limits which mesh addresses may use the gateway; pass member
    addresses when membership is enforced. Defaults to the whole mesh.
    """
    sources = sources or [YGG_PREFIX]
    _set_forwarding(True)
    for table, spec in _rules(sources):
        _ensure_rule(table, spec)
    _write_state({'exit_node': True, 'exit_sources': sources})
    return status()


def disable():
    """Stop acting as an exit gateway. Idempotent."""
    sources = _read_state().get('exit_sources') or [YGG_PREFIX]
    for table, spec in _rules(sources):
        _remove_rule(table, spec)
    _set_forwarding(False)
    _write_state({'exit_node': False})
    return status()


def status():
    """Report current exit-node state based on live rules + saved intent."""
    sources = _read_state().get('exit_sources') or [YGG_PREFIX]
    try:
        rules_present = all(_rule_present(t, s) for t, s in _rules(sources))
    except ExitNodeError:
        rules_present = False
    return {
        'enabled': rules_present,
        'forwarding': _read_forwarding(),
        'interface': IFNAME,
        'scoped_to_members': sources != [YGG_PREFIX],
        'advertised_prefix': '::/0 (configure on client nodes)',
        'saved_intent': _saved_state(),
    }


# =============================================================================
# Client side: route this node's traffic THROUGH another node's exit gateway.
#
# This is the consumer half of the exit-node feature (the Tailscale "use exit
# node" toggle). We add an IPv6 route for a chosen prefix via the exit node's
# Yggdrasil address over the mesh interface. The Yggdrasil range (0200::/7)
# stays on a more-specific route, so mesh and the path to the exit node itself
# keep working.
#
# Full-tunnel (::/0) is supported but experimental: if your underlay peering
# uses IPv6, forcing all IPv6 through the mesh can be disruptive. Prefer a
# specific destination prefix, or ensure underlay peering is over IPv4.
# =============================================================================
def _ip(args, check=True):
    try:
        return subprocess.run(
            ['ip'] + args, capture_output=True, text=True, timeout=10, check=check,
        )
    except FileNotFoundError:
        raise ExitNodeError('ip (iproute2) not found in container')
    except subprocess.TimeoutExpired:
        raise ExitNodeError('ip command timed out')
    except subprocess.CalledProcessError as e:
        raise ExitNodeError(f"ip failed: {e.stderr.strip() or e}")


def _save_client_state(state):
    _write_state({'client_exit': state})


def _saved_client_state():
    return _read_state().get('client_exit') or {}


def use_exit_node(address, prefix='::/0'):
    """Route ``prefix`` (default all IPv6) through the exit node at ``address``."""
    if not address:
        raise ExitNodeError('Exit node address is required')
    # Replace is idempotent: it adds or overwrites the route.
    _ip(['-6', 'route', 'replace', prefix, 'via', address, 'dev', IFNAME])
    _save_client_state({'address': address, 'prefix': prefix})
    return client_status()


def clear_exit_node():
    """Stop routing traffic through a remote exit node."""
    state = _saved_client_state()
    prefix = state.get('prefix', '::/0')
    if state:
        # Best-effort delete; ignore "no such route".
        _ip(['-6', 'route', 'del', prefix], check=False)
    _save_client_state({})
    return client_status()


def client_status():
    """Report whether this node is routing through a remote exit node."""
    state = _saved_client_state()
    address = state.get('address')
    prefix = state.get('prefix', '::/0')
    active = False
    if address:
        try:
            shown = _ip(['-6', 'route', 'show', prefix], check=False).stdout
            active = f'via {address}' in shown
        except ExitNodeError:
            active = False
    return {
        'enabled': active,
        'exit_address': address,
        'prefix': prefix,
        'interface': IFNAME,
    }
