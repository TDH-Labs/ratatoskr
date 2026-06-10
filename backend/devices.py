#!/usr/bin/env python3
"""
Device book for Ratatoskr.

Yggdrasil has no coordination server, so there is no global, automatic device
inventory like Tailscale's. Instead, each node keeps its *own* address book of
the machines it cares about: a friendly name mapped to a Yggdrasil address.
This is the sovereign analogue of Tailscale's "My Devices" / MagicDNS -- it
lives entirely on this node, with no central account.

Online status is determined by pinging each device's Yggdrasil address over the
mesh (ICMPv6), which is the most reliable end-to-end reachability signal.
"""

import os
import re
import json
import ipaddress
import subprocess
from datetime import datetime, timezone
from concurrent.futures import ThreadPoolExecutor

DEVICES_FILE = os.environ.get('COMMANDER_DEVICES', '/etc/yggdrasil/commander-devices.json')

# Yggdrasil node addresses live in 0200::/7.
YGG_NETWORK = ipaddress.IPv6Network('0200::/7')

_NAME_RE = re.compile(r'^[A-Za-z0-9][A-Za-z0-9 _.-]{0,62}$')
_PING_TIME_RE = re.compile(r'time[=<]([0-9.]+)\s*ms')


class DeviceError(Exception):
    """Raised for invalid device-book operations."""


def is_ygg_address(addr):
    """True if addr is a valid Yggdrasil node address (0200::/7)."""
    try:
        return ipaddress.IPv6Address(addr) in YGG_NETWORK
    except ipaddress.AddressValueError:
        return False


def normalize_address(addr):
    """Return the canonical (compressed) form of an IPv6 address."""
    return str(ipaddress.IPv6Address(addr))


def _load():
    try:
        with open(DEVICES_FILE) as f:
            data = json.load(f)
        return data.get('devices', [])
    except (FileNotFoundError, json.JSONDecodeError):
        return []


def _save(devices):
    try:
        tmp = f"{DEVICES_FILE}.tmp"
        with open(tmp, 'w') as f:
            json.dump({'devices': devices}, f, indent=2)
        os.replace(tmp, DEVICES_FILE)
    except OSError as e:
        raise DeviceError(f"Could not write device book: {e}")


def _ping(address, timeout=1):
    """Return (online: bool, latency_ms: float|None) for a Yggdrasil address."""
    try:
        result = subprocess.run(
            ['ping', '-6', '-c', '1', '-W', str(timeout), address],
            capture_output=True, text=True, timeout=timeout + 2,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        return False, None
    if result.returncode != 0:
        return False, None
    match = _PING_TIME_RE.search(result.stdout)
    return True, (float(match.group(1)) if match else None)


def add_device(name, address, notes=''):
    """Add (or fail on duplicate) a device. Returns the stored record."""
    name = (name or '').strip()
    if not _NAME_RE.match(name):
        raise DeviceError('Name must be 1-63 chars: letters, digits, space, . _ -')
    if not is_ygg_address(address):
        raise DeviceError('Address must be a valid Yggdrasil address (0200::/7)')
    address = normalize_address(address)

    devices = _load()
    if any(d['address'] == address for d in devices):
        raise DeviceError('A device with that address already exists')
    if any(d['name'].lower() == name.lower() for d in devices):
        raise DeviceError('A device with that name already exists')

    record = {
        'name': name,
        'address': address,
        'notes': (notes or '').strip(),
        'added': datetime.now(timezone.utc).isoformat(timespec='seconds'),
    }
    devices.append(record)
    _save(devices)
    return record


def update_device(address, name=None, notes=None):
    """Rename / re-note an existing device."""
    address = normalize_address(address)
    devices = _load()
    target = next((d for d in devices if d['address'] == address), None)
    if target is None:
        raise DeviceError('Device not found')
    if name is not None:
        name = name.strip()
        if not _NAME_RE.match(name):
            raise DeviceError('Name must be 1-63 chars: letters, digits, space, . _ -')
        if any(d['address'] != address and d['name'].lower() == name.lower() for d in devices):
            raise DeviceError('A device with that name already exists')
        target['name'] = name
    if notes is not None:
        target['notes'] = notes.strip()
    _save(devices)
    return target


def remove_device(address):
    """Remove a device by address. Returns True if something was removed."""
    address = normalize_address(address)
    devices = _load()
    remaining = [d for d in devices if d['address'] != address]
    if len(remaining) == len(devices):
        return False
    _save(remaining)
    return True


def list_devices(check_online=True):
    """Return all devices, optionally annotated with live reachability."""
    devices = _load()
    if not check_online or not devices:
        for d in devices:
            d.setdefault('online', None)
            d.setdefault('latency_ms', None)
        return devices

    def probe(d):
        online, latency = _ping(d['address'])
        return {**d, 'online': online, 'latency_ms': latency}

    with ThreadPoolExecutor(max_workers=min(16, len(devices))) as pool:
        return list(pool.map(probe, devices))


def hosts_export(domain='ygg'):
    """
    Render the device book as /etc/hosts lines (a MagicDNS-lite export):

        200:...   laptop laptop.ygg

    Users can paste these into their hosts file to use friendly names.
    """
    lines = ['# Ratatoskr device book',
             '# Generated for local name resolution. Paste into /etc/hosts.']
    for d in _load():
        host = d['name'].replace(' ', '-').lower()
        lines.append(f"{d['address']}\t{host} {host}.{domain}")
    return '\n'.join(lines) + '\n'
