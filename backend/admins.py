#!/usr/bin/env python3
"""
Remote-admin device tokens for Ratatoskr.

Lets a paired device (e.g. a phone) drive management endpoints over the mesh,
under two independent factors that are enforced *together*:

  1. Network identity -- the request must originate from a Yggdrasil address
     (0200::/7) that is bound to an admin record. Yggdrasil addresses are
     self-certifying (address = hash of node key) and, for a TCP connection,
     unspoofable, so this authenticates the calling device's key for free.
  2. Bearer proof -- a high-entropy token, minted at pairing and bound to that
     device's mesh address, stored only as a salted hash.

A stolen token is useless without also controlling the enrolled node's
Yggdrasil key; a compromised member node without the token cannot administer.

Enrollment and revocation happen from loopback only (you authorize a phone by
being at the node once). This is per-node: each node decides who may administer
it. Tokens never leave this node's config volume and are never logged.

Secrets note: only a salted SHA-256 of each token is stored. The plaintext is
returned exactly once, at creation.
"""

import os
import json
import hmac
import hashlib
import secrets
import ipaddress
from datetime import datetime, timezone, timedelta

STATE_FILE = os.environ.get('COMMANDER_ADMINS', '/etc/yggdrasil/commander-admins.json')
AUDIT_FILE = os.environ.get('COMMANDER_AUDIT', '/etc/yggdrasil/commander-audit.log')

TOKEN_PREFIX = 'rk_'                    # aids secret-scanning / gitignore
TOKEN_BYTES = 32                       # 256-bit tokens
DEFAULT_TTL_DAYS = 90                  # 0 disables expiry
CLAIM_WINDOW = timedelta(minutes=10)   # claim-on-first-use binding window


class AdminError(Exception):
    """Raised for invalid admin-device operations."""


def _now():
    return datetime.now(timezone.utc)


def _iso(dt):
    return dt.isoformat(timespec='seconds')


def _parse(ts):
    if not ts:
        return None
    try:
        return datetime.fromisoformat(ts)
    except (ValueError, TypeError):
        return None


def _norm(addr):
    """Canonical (compressed) IPv6 form, or None if not an address."""
    try:
        return str(ipaddress.IPv6Address(addr))
    except (ipaddress.AddressValueError, ValueError):
        return None


# -----------------------------------------------------------------------------
# Persistence (atomic, 0600 -- these are credentials)
# -----------------------------------------------------------------------------
def load_state():
    try:
        with open(STATE_FILE) as f:
            data = json.load(f)
    except (FileNotFoundError, json.JSONDecodeError):
        return {'admins': []}
    data.setdefault('admins', [])
    return data


def save_state(state):
    try:
        tmp = f"{STATE_FILE}.tmp"
        with open(tmp, 'w') as f:
            json.dump(state, f, indent=2)
        os.chmod(tmp, 0o600)
        os.replace(tmp, STATE_FILE)
    except OSError as e:
        raise AdminError(f"Could not write admin state: {e}")


# -----------------------------------------------------------------------------
# Token hashing
# -----------------------------------------------------------------------------
def _hash(token, salt):
    # Tokens are 256-bit random, so a fast salted hash is sufficient: there is
    # no low-entropy password to brute-force, only an infeasible keyspace.
    return hashlib.sha256(bytes.fromhex(salt) + token.encode()).hexdigest()


# -----------------------------------------------------------------------------
# Public (non-sensitive) view
# -----------------------------------------------------------------------------
def public_record(rec):
    """A record without the hash/salt -- safe to return over the API."""
    return {
        'id': rec['id'],
        'name': rec['name'],
        'bound_address': rec.get('bound_address'),
        'claimed': rec.get('bound_address') is not None,
        'created': rec.get('created'),
        'last_seen': rec.get('last_seen'),
        'expires': rec.get('expires'),
    }


# -----------------------------------------------------------------------------
# Enrollment / revocation (callers must gate these to loopback)
# -----------------------------------------------------------------------------
def add_device(name, bound_address=None, ttl_days=DEFAULT_TTL_DAYS):
    """Create an admin device, returning (public_record, plaintext_token).

    The token is returned exactly once and never stored in the clear. If
    `bound_address` is given the token is usable only from that mesh address;
    otherwise it is claim-on-first-use within CLAIM_WINDOW.
    """
    if bound_address is not None:
        bound_address = _norm(bound_address)
        if bound_address is None:
            raise AdminError('bound address must be a valid IPv6 (Yggdrasil) address')

    state = load_state()
    token = TOKEN_PREFIX + secrets.token_urlsafe(TOKEN_BYTES)
    salt = secrets.token_hex(16)
    now = _now()
    rec = {
        'id': secrets.token_hex(4),
        'name': (name or 'device').strip()[:64] or 'device',
        'bound_address': bound_address,
        'token_sha256': _hash(token, salt),
        'salt': salt,
        'created': _iso(now),
        'last_seen': None,
        'expires': _iso(now + timedelta(days=ttl_days)) if ttl_days else None,
        'claim_deadline': None if bound_address else _iso(now + CLAIM_WINDOW),
    }
    state['admins'].append(rec)
    save_state(state)
    return public_record(rec), token


def list_devices():
    """Non-sensitive list of admin devices (never the hash/salt/token)."""
    return [public_record(r) for r in load_state()['admins']]


def revoke_device(device_id):
    """Remove an admin device. Immediate and local. Returns True if removed."""
    state = load_state()
    remaining = [r for r in state['admins'] if r['id'] != device_id]
    if len(remaining) == len(state['admins']):
        return False
    state['admins'] = remaining
    save_state(state)
    return True


# -----------------------------------------------------------------------------
# Verification (the hot path)
# -----------------------------------------------------------------------------
def _expired(rec, now):
    exp = _parse(rec.get('expires'))
    return exp is not None and now >= exp


def verify(token, source_address):
    """Return the matched record's public view if `token` is valid from
    `source_address`, else None.

    Uses constant-time comparison, enforces expiry, and binds a
    claim-on-first-use token to `source_address` on first successful use.
    """
    if not token or not source_address:
        return None
    source = _norm(source_address)
    if source is None:
        return None

    state = load_state()
    now = _now()
    matched = None
    for rec in state['admins']:
        candidate = _hash(token, rec['salt'])
        if not hmac.compare_digest(candidate, rec['token_sha256']):
            continue
        # The token matches this record; now apply policy.
        if _expired(rec, now):
            return None
        bound = rec.get('bound_address')
        if bound is None:
            # Claim-on-first-use: must be inside the window, then pin forever.
            deadline = _parse(rec.get('claim_deadline'))
            if deadline is None or now > deadline:
                return None
            rec['bound_address'] = source
            rec['claim_deadline'] = None
        elif bound != source:
            return None
        rec['last_seen'] = _iso(now)
        matched = rec
        break

    if matched is not None:
        save_state(state)
        return public_record(matched)
    return None


# -----------------------------------------------------------------------------
# Audit log (best-effort; never breaks a request)
# -----------------------------------------------------------------------------
def audit(action, source, device=None):
    """Append a JSON line recording an admin action. Seeds the regulated-track
    audit-logging roadmap item; failures are swallowed."""
    try:
        line = json.dumps({
            'ts': _iso(_now()),
            'action': action,
            'source': source,
            'device': device,
        }, sort_keys=True)
        with open(AUDIT_FILE, 'a') as f:
            f.write(line + '\n')
    except OSError:
        pass
