#!/usr/bin/env python3
"""
Sovereign network membership for Ratatoskr.

Model: the first device "creates" a network and becomes its owner. Ownership is
anchored to a dedicated ed25519 *network key* (separate from the Yggdrasil node
key, so it can be backed up or handed to a co-admin). The owner maintains a
roster of member devices, signed by the network key. Members pin the network
public key at join time and verify every roster they sync against it, so no
third party -- and no compromised transport -- can forge membership.

This is a minimal, self-hosted coordinator: it is only needed when membership
*changes* (join/approve/revoke), never for traffic. Yggdrasil handles routing
and identity; this layer adds a signed notion of "who belongs".

Secrets note: the network private key is sensitive. It lives only on the
owner/admin device's config volume (gitignored) and is never logged.
"""

import os
import json
from datetime import datetime, timezone

from nacl.signing import SigningKey, VerifyKey
from nacl.encoding import HexEncoder
from nacl.exceptions import BadSignatureError

STATE_FILE = os.environ.get('COMMANDER_NETWORK', '/etc/yggdrasil/commander-network.json')

ROLE_NONE = 'none'
ROLE_OWNER = 'owner'    # holds the network private key
ROLE_MEMBER = 'member'  # holds only the pinned network public key + cached roster


class NetworkError(Exception):
    """Raised for invalid membership operations."""


def _now():
    return datetime.now(timezone.utc).isoformat(timespec='seconds')


# -----------------------------------------------------------------------------
# State persistence
# -----------------------------------------------------------------------------
def load_state():
    try:
        with open(STATE_FILE) as f:
            return json.load(f)
    except (FileNotFoundError, json.JSONDecodeError):
        return {'role': ROLE_NONE}


def save_state(state):
    try:
        tmp = f"{STATE_FILE}.tmp"
        with open(tmp, 'w') as f:
            json.dump(state, f, indent=2)
        os.chmod(tmp, 0o600)  # contains the network private key when owner
        os.replace(tmp, STATE_FILE)
    except OSError as e:
        raise NetworkError(f"Could not write network state: {e}")


# -----------------------------------------------------------------------------
# Roster signing / verification
# -----------------------------------------------------------------------------
def _canonical(body):
    """Deterministic bytes for signing (stable key order, no whitespace)."""
    return json.dumps(body, sort_keys=True, separators=(',', ':')).encode('utf-8')


def sign_roster(body, signing_key_hex):
    """Return a roster dict = body + detached signature (hex)."""
    sk = SigningKey(signing_key_hex, encoder=HexEncoder)
    signature = sk.sign(_canonical(body)).signature
    return {**body, 'signature': signature.hex()}


def verify_roster(roster, network_id):
    """Verify a roster's signature against the network public key (hex)."""
    if not roster or 'signature' not in roster:
        return False
    body = {k: v for k, v in roster.items() if k != 'signature'}
    if body.get('network_id') != network_id:
        return False
    try:
        VerifyKey(network_id, encoder=HexEncoder).verify(
            _canonical(body), bytes.fromhex(roster['signature']))
        return True
    except (BadSignatureError, ValueError):
        return False


def fingerprint(network_id):
    """Short, human-verifiable fingerprint of the network key."""
    h = network_id.lower()
    return ':'.join(h[i:i + 4] for i in range(0, min(16, len(h)), 4))


# -----------------------------------------------------------------------------
# Owner operations
# -----------------------------------------------------------------------------
def _build_and_sign(state):
    """(Re)build the signed roster from the current member set and bump version."""
    prev = (state.get('roster') or {}).get('version', 0)
    body = {
        'network_id': state['network_id'],
        'version': prev + 1,
        'updated': _now(),
        'members': state['members'],
    }
    state['roster'] = sign_roster(body, state['network_privkey'])
    return state


def create_network(self_name, ygg_address, node_key):
    """Generate a new network and become its owner. Returns the new state."""
    state = load_state()
    if state.get('role') != ROLE_NONE:
        raise NetworkError('This node already belongs to a network')
    if not (self_name and ygg_address and node_key):
        raise NetworkError('Node identity (name, address, key) is required')

    sk = SigningKey.generate()
    network_id = sk.verify_key.encode(encoder=HexEncoder).decode()

    state = {
        'role': ROLE_OWNER,
        'network_id': network_id,
        'network_privkey': sk.encode(encoder=HexEncoder).decode(),
        'self': {'name': self_name, 'ygg_address': ygg_address, 'node_key': node_key},
        'members': [{
            'name': self_name, 'ygg_address': ygg_address, 'node_key': node_key,
            'role': ROLE_OWNER, 'added': _now(),
        }],
        'pending': [],
        'enforcement': False,
    }
    _build_and_sign(state)
    save_state(state)
    return state


def add_join_request(name, ygg_address, node_key):
    """Queue an incoming join request (called on the owner, by a joiner)."""
    state = load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('This node does not own a network')
    if any(m['node_key'] == node_key for m in state['members']):
        raise NetworkError('Device is already a member')
    pending = state.setdefault('pending', [])
    if not any(p['node_key'] == node_key for p in pending):
        pending.append({'name': name, 'ygg_address': ygg_address,
                        'node_key': node_key, 'requested': _now()})
        save_state(state)
    return {'status': 'pending'}


def approve(node_key):
    """Approve a pending join request -> add to roster + re-sign."""
    state = load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('This node does not own a network')
    req = next((p for p in state.get('pending', []) if p['node_key'] == node_key), None)
    if req is None:
        raise NetworkError('No pending request for that device')
    state['members'].append({
        'name': req['name'], 'ygg_address': req['ygg_address'],
        'node_key': req['node_key'], 'role': ROLE_MEMBER, 'added': _now(),
    })
    state['pending'] = [p for p in state['pending'] if p['node_key'] != node_key]
    _build_and_sign(state)
    save_state(state)
    return state


def deny(node_key):
    """Drop a pending join request."""
    state = load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('This node does not own a network')
    state['pending'] = [p for p in state.get('pending', []) if p['node_key'] != node_key]
    save_state(state)
    return {'status': 'denied'}


def revoke(node_key):
    """Remove a member -> re-sign roster. Members drop it on next sync."""
    state = load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('This node does not own a network')
    if state['self']['node_key'] == node_key:
        raise NetworkError('The owner cannot revoke itself')
    before = len(state['members'])
    state['members'] = [m for m in state['members'] if m['node_key'] != node_key]
    if len(state['members']) == before:
        raise NetworkError('Member not found')
    _build_and_sign(state)
    save_state(state)
    return state


def export_key():
    """Return the network private key for backup / handing to a co-admin."""
    state = load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('Only an owner can export the network key')
    return {
        'network_id': state['network_id'],
        'network_privkey': state['network_privkey'],
        'roster': state.get('roster'),
    }


def import_key(network_privkey, self_name, ygg_address, node_key, roster=None):
    """Become a co-owner by importing the network private key."""
    state = load_state()
    if state.get('role') != ROLE_NONE:
        raise NetworkError('This node already belongs to a network')
    try:
        sk = SigningKey(network_privkey, encoder=HexEncoder)
        network_id = sk.verify_key.encode(encoder=HexEncoder).decode()
    except (ValueError, TypeError):
        raise NetworkError('Invalid network key')

    members = (roster or {}).get('members') if roster else None
    if not members:
        members = [{'name': self_name, 'ygg_address': ygg_address,
                    'node_key': node_key, 'role': ROLE_OWNER, 'added': _now()}]
    state = {
        'role': ROLE_OWNER,
        'network_id': network_id,
        'network_privkey': network_privkey,
        'self': {'name': self_name, 'ygg_address': ygg_address, 'node_key': node_key},
        'members': members,
        'pending': [],
        'enforcement': False,
    }
    _build_and_sign(state)
    save_state(state)
    return state


# -----------------------------------------------------------------------------
# Member operations
# -----------------------------------------------------------------------------
def join(network_id, owner_address, self_name, ygg_address, node_key):
    """
    Pin a network and record intent to join. The actual request to the owner is
    sent by the caller (app layer) over the mesh; this stores local state so the
    node knows whose roster to trust.
    """
    state = load_state()
    if state.get('role') != ROLE_NONE:
        raise NetworkError('This node already belongs to a network')
    try:
        VerifyKey(network_id, encoder=HexEncoder)  # validate it is a real key
    except (ValueError, TypeError):
        raise NetworkError('Invalid network id')
    state = {
        'role': ROLE_MEMBER,
        'network_id': network_id,
        'owner_address': owner_address,
        'self': {'name': self_name, 'ygg_address': ygg_address, 'node_key': node_key},
        'roster': None,
        'enforcement': False,
        'joined_pending': True,
    }
    save_state(state)
    return state


def apply_synced_roster(roster):
    """Verify and cache a roster pulled from the owner. Returns the new state."""
    state = load_state()
    if state.get('role') != ROLE_MEMBER:
        raise NetworkError('Only members sync rosters')
    if not verify_roster(roster, state['network_id']):
        raise NetworkError('Roster signature verification failed')
    cached = state.get('roster')
    if cached and roster.get('version', 0) < cached.get('version', 0):
        raise NetworkError('Refusing to apply an older roster version')
    state['roster'] = roster
    state['joined_pending'] = not any(
        m['node_key'] == state['self']['node_key'] for m in roster.get('members', []))
    save_state(state)
    return state


def leave():
    """Reset this node to belonging to no network."""
    save_state({'role': ROLE_NONE})
    return {'role': ROLE_NONE}


# -----------------------------------------------------------------------------
# Shared helpers
# -----------------------------------------------------------------------------
def member_addresses(state=None):
    """Yggdrasil addresses of all current members (drives the firewall)."""
    state = state or load_state()
    roster = state.get('roster') or {}
    return [m['ygg_address'] for m in roster.get('members', []) if m.get('ygg_address')]


def invite(state=None):
    """Public invite payload a new device needs to request joining."""
    state = state or load_state()
    if state.get('role') != ROLE_OWNER:
        raise NetworkError('Only an owner can generate invites')
    return {
        'network_id': state['network_id'],
        'owner_address': state['self']['ygg_address'],
        'fingerprint': fingerprint(state['network_id']),
    }


def public_status(state=None):
    """Non-sensitive status for the UI (never includes the private key)."""
    state = state or load_state()
    role = state.get('role', ROLE_NONE)
    roster = state.get('roster') or {}
    out = {
        'role': role,
        'network_id': state.get('network_id'),
        'fingerprint': fingerprint(state['network_id']) if state.get('network_id') else None,
        'member_count': len(roster.get('members', [])),
        'members': roster.get('members', []),
        'roster_version': roster.get('version', 0),
        'enforcement': state.get('enforcement', False),
    }
    if role == ROLE_OWNER:
        out['pending'] = state.get('pending', [])
    if role == ROLE_MEMBER:
        out['owner_address'] = state.get('owner_address')
        out['joined_pending'] = state.get('joined_pending', False)
    return out
