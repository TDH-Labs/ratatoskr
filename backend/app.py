#!/usr/bin/env python3
"""
Ratatoskr - Backend API Server

Zero-config appliance for sovereign network management. Talks to a local
Yggdrasil node over its admin socket and serves the static frontend.
"""

import os
import json
import socket
import base64
import random
import mimetypes
from io import BytesIO
from pathlib import Path

from flask import Flask, jsonify, send_from_directory, request
from flask_cors import CORS
import qrcode
import requests

from functools import wraps
from ipaddress import ip_address

import exit_node
import devices
import network
import firewall
import admins

app = Flask(__name__, static_folder=None)

# CORS: auth is bearer-token (Authorization header), never cookies, so there are
# no ambient credentials and CSRF does not apply -- a wildcard origin is safe
# because a third-party site still cannot read a user's token. Origins can be
# locked down with RATATOSKR_CORS_ORIGINS (comma-separated) for defence in depth.
_cors_origins = os.environ.get('RATATOSKR_CORS_ORIGINS', '*')
CORS(
    app,
    resources={r"/api/*": {
        "origins": '*' if _cors_origins == '*'
                   else [o.strip() for o in _cors_origins.split(',') if o.strip()],
    }},
    allow_headers=["Authorization", "Content-Type"],
    supports_credentials=False,
)

# Ensure the PWA manifest is served with the correct MIME type (Python's
# mimetypes table doesn't know .webmanifest out of the box).
mimetypes.add_type('application/manifest+json', '.webmanifest')

# -----------------------------------------------------------------------------
# Configuration (all overridable via environment)
# -----------------------------------------------------------------------------
FRONTEND_BUILD_DIR = Path(__file__).parent.parent / 'frontend' / 'out'
YGGDRASIL_SOCKET = os.environ.get('YGGDRASIL_SOCKET', '/var/run/yggdrasil/yggdrasil.sock')
YGGDRASIL_CONFIG = os.environ.get('YGGDRASIL_CONFIG', '/etc/yggdrasil/yggdrasil.conf')
PUBLIC_PEERS_URL = os.environ.get(
    'PUBLIC_PEERS_URL',
    'https://publicpeers.neilalexander.dev/publicnodes.json',
)
# Port advertised in peering invites. Must match the node's inbound Listen port.
PEER_LISTEN_PORT = os.environ.get('PEER_LISTEN_PORT', '9001')
# Optional: the publicly reachable host/IP of this node, used for invites.
# Left unset by default; detected at runtime if absent. Never hardcoded.
PUBLIC_ADDRESS = os.environ.get('PUBLIC_ADDRESS', '').strip()

BACKEND_VERSION = '0.4.0'


class YggdrasilSocket:
    """
    Client for the Yggdrasil admin socket.

    Yggdrasil does NOT speak JSON-RPC. A request is a single JSON object:

        {"keepalive": false, "request": "getSelf", "arguments": {...}}

    and the reply is:

        {"request": {...}, "response": {...}, "status": "success"}

    or, on failure:

        {"request": {...}, "status": "error", "error": "..."}
    """

    def __init__(self, socket_path=None):
        self.socket_path = socket_path or YGGDRASIL_SOCKET

    def send_command(self, request_name, arguments=None):
        """
        Send a single admin request and return its ``response`` payload.

        Args:
            request_name (str): admin verb, e.g. 'getSelf', 'getPeers', 'addPeer'.
            arguments (dict): optional arguments for the request.

        Returns:
            dict: the contents of the ``response`` field (or {} if absent).

        Raises:
            ConnectionError: socket missing/unreachable.
            ValueError: the node returned a non-success status.
        """
        if not os.path.exists(self.socket_path):
            raise ConnectionError(f"Yggdrasil socket not found at {self.socket_path}")

        payload = {"keepalive": False, "request": request_name}
        if arguments:
            payload["arguments"] = arguments

        try:
            sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            sock.settimeout(10)
            sock.connect(self.socket_path)
            sock.sendall((json.dumps(payload) + "\n").encode("utf-8"))

            # With keepalive=false the node closes the connection after replying,
            # so we can safely read until EOF.
            chunks = []
            while True:
                chunk = sock.recv(8192)
                if not chunk:
                    break
                chunks.append(chunk)
            sock.close()
        except socket.timeout:
            raise ConnectionError(f"Timeout talking to {self.socket_path}")
        except OSError as e:
            raise ConnectionError(f"Socket error on {self.socket_path}: {e}")

        raw = b"".join(chunks).decode("utf-8").strip()
        if not raw:
            raise ConnectionError("Empty response from Yggdrasil admin socket")

        try:
            message = json.loads(raw)
        except json.JSONDecodeError as e:
            raise ValueError(f"Invalid JSON from admin socket: {e}")

        if message.get("status") != "success":
            raise ValueError(message.get("error", "Unknown admin error"))

        return message.get("response", {}) or {}


# -----------------------------------------------------------------------------
# Yggdrasil config helpers
#
# The node's config is generated as JSON at startup (see yggdrasil/entrypoint.sh)
# and lives on a volume shared with this container. We only ever READ an existing,
# valid config and write it back with our edits applied, so node identity
# (PrivateKey) and any other settings are preserved. We never fabricate a config.
# -----------------------------------------------------------------------------
def read_yggdrasil_config():
    """Return the parsed config dict, or None if it can't be read."""
    try:
        with open(YGGDRASIL_CONFIG, 'r') as f:
            return json.loads(f.read())
    except (FileNotFoundError, json.JSONDecodeError):
        return None


def write_yggdrasil_config(config):
    """Write the config back as JSON. Returns True on success."""
    try:
        tmp = f"{YGGDRASIL_CONFIG}.tmp"
        with open(tmp, 'w') as f:
            json.dump(config, f, indent=2)
        os.replace(tmp, YGGDRASIL_CONFIG)
        return True
    except OSError as e:
        print(f"Error writing config: {e}")
        return False


def persist_peer(uri, add=True):
    """
    Add or remove a peer in the on-disk config so it survives node restarts.

    This is best-effort: the authoritative, immediate change happens via the
    admin socket (addPeer/removePeer). Returns True if the config was updated.
    """
    config = read_yggdrasil_config()
    if config is None:
        return False
    peers = config.get('Peers') or []
    changed = False
    if add:
        if uri not in peers:
            peers.append(uri)
            changed = True
    else:
        if uri in peers:
            peers = [p for p in peers if p != uri]
            changed = True
    if changed:
        config['Peers'] = peers
        return write_yggdrasil_config(config)
    return False


def normalize_peer(p):
    """Map raw admin-socket peer fields to the shape the frontend expects."""
    return {
        'uri': p.get('uri', p.get('remote', '')),
        'address': p.get('address', p.get('ip', '')),
        'key': p.get('key', ''),
        'port': p.get('port', 0),
        'priority': p.get('priority', 0),
        'cost': p.get('cost', 0),
        'up': p.get('up', False),
        'inbound': p.get('inbound', False),
        'uptime': p.get('uptime', 0),
        'bytes_sent': p.get('bytes_sent', p.get('tx_bytes', 0)),
        'bytes_recv': p.get('bytes_recvd', p.get('bytes_recv', p.get('rx_bytes', 0))),
        'latency_ms': p.get('latency_ms', 0),
    }


def detect_public_address():
    """
    Determine this node's publicly reachable address for peering invites.

    Order: explicit PUBLIC_ADDRESS env -> runtime public-IP lookup -> none.
    No address is ever hardcoded; the lookup happens at request time.
    Returns (address_or_None, source).
    """
    if PUBLIC_ADDRESS:
        return PUBLIC_ADDRESS, 'configured'
    for url in ('https://api.ipify.org', 'https://ifconfig.me/ip'):
        try:
            r = requests.get(url, timeout=5)
            r.raise_for_status()
            ip = r.text.strip()
            if ip:
                return ip, 'auto-detected'
        except requests.RequestException:
            continue
    return None, 'unknown'


# -----------------------------------------------------------------------------
# Network membership helpers
# -----------------------------------------------------------------------------
def local_only(view):
    """
    Restrict an endpoint to loopback callers.

    Management of the network (create/approve/revoke/keys/enforcement) is done
    by the operator from the device itself. This is how we authenticate the
    owner without a token system: only the join-request and signed-roster
    endpoints are reachable over the mesh; everything else is loopback-only.
    """
    @wraps(view)
    def wrapper(*args, **kwargs):
        try:
            if not ip_address(request.remote_addr).is_loopback:
                return jsonify({'error': 'This action can only be performed locally'}), 403
        except ValueError:
            return jsonify({'error': 'Could not verify caller'}), 403
        return view(*args, **kwargs)
    return wrapper


def _bearer_token(req):
    """Extract a bearer token from the Authorization header, or '' if absent."""
    auth = req.headers.get('Authorization', '')
    if auth.startswith('Bearer '):
        return auth[len('Bearer '):].strip()
    return ''


def require_admin(view):
    """
    Gate an operational endpoint behind local-or-mesh-admin access.

    Allowed if EITHER:
      - the caller is loopback (the local trusted path), OR
      - the caller is on the Yggdrasil mesh (0200::/7) AND presents a valid
        bearer token bound to that mesh address (see admins.verify).

    Any other caller (LAN/public IP, or a mesh caller without a valid token) is
    refused -- so exposing the port off-mesh never exposes management. Reserved
    for *operational* actions; key export/import and admin enrollment stay
    loopback-only (local_only) so the trust anchor can't be exfiltrated and new
    admins can't be minted remotely.
    """
    @wraps(view)
    def wrapper(*args, **kwargs):
        addr = request.remote_addr
        try:
            ip = ip_address(addr)
        except (ValueError, TypeError):
            return jsonify({'error': 'Could not verify caller'}), 403
        if ip.is_loopback:
            return view(*args, **kwargs)
        # Remote path: must be over the mesh AND carry a valid bound token.
        if not devices.is_ygg_address(addr):
            return jsonify({'error': 'This action requires local or mesh-admin access'}), 403
        rec = admins.verify(_bearer_token(request), addr)
        if not rec:
            return jsonify({'error': 'Admin authentication required'}), 401
        admins.audit(request.path, addr, rec.get('id'))
        return view(*args, **kwargs)
    return wrapper


def get_self_identity():
    """Return this node's (ygg_address, node_key) from the admin socket."""
    result = YggdrasilSocket().send_command('getSelf')
    return result.get('address', ''), result.get('key', '')


def reapply_enforcement():
    """Refresh the membership firewall from current state, if enforcement is on."""
    state = network.load_state()
    if not state.get('enforcement'):
        return
    members = set(network.member_addresses(state))
    self_addr = (state.get('self') or {}).get('ygg_address')
    if self_addr:
        members.add(self_addr)  # never lock ourselves out
    firewall.apply(sorted(members), int(os.environ.get('PORT', '8080')))


def apply_private_mode(enabled, member_keys):
    """
    Config-level peering lock: in private mode the node drops public peers and
    only accepts peerings from member node keys (AllowedPublicKeys). Takes
    effect on node restart; the firewall provides immediate enforcement.
    """
    config = read_yggdrasil_config()
    if config is None:
        return False
    if enabled:
        config['AllowedPublicKeys'] = list(member_keys)
        config['Peers'] = []
    else:
        config['AllowedPublicKeys'] = []
    return write_yggdrasil_config(config)


# =============================================================================
# API ENDPOINTS
# =============================================================================
@app.route('/api/status')
def api_status():
    """Health check: backend up + whether the admin socket actually responds."""
    socket_exists = os.path.exists(YGGDRASIL_SOCKET)
    socket_responsive = False
    if socket_exists:
        try:
            YggdrasilSocket().send_command('getSelf')
            socket_responsive = True
        except (ConnectionError, ValueError):
            pass

    return jsonify({
        'status': 'ok',
        'yggdrasil_socket': 'connected' if socket_responsive else 'disconnected',
        'socket_path': YGGDRASIL_SOCKET,
        'socket_exists': socket_exists,
        'socket_responsive': socket_responsive,
        'backend_version': BACKEND_VERSION,
    })


@app.route('/api/self')
def api_self():
    """Return information about this node (from getSelf)."""
    try:
        result = YggdrasilSocket().send_command('getSelf')
        return jsonify({
            'address': result.get('address', ''),
            'key': result.get('key', ''),
            'subnet': result.get('subnet', ''),
            'routing_entries': result.get('routing_entries', 0),
            'build_name': result.get('build_name', ''),
            'build_version': result.get('build_version', ''),
        })
    except ConnectionError as e:
        return jsonify({'error': str(e)}), 503
    except ValueError as e:
        return jsonify({'error': str(e)}), 502


@app.route('/api/peers', methods=['GET'])
def api_peers():
    """Return connected peers."""
    try:
        result = YggdrasilSocket().send_command('getPeers')
        peers = [normalize_peer(p) for p in result.get('peers', [])]
        return jsonify({'peers': peers})
    except ConnectionError as e:
        return jsonify({'error': str(e)}), 503
    except ValueError as e:
        return jsonify({'error': str(e)}), 502


@app.route('/api/peers', methods=['POST'])
def api_add_peer():
    """Add a peer at runtime (and persist it). Body: {"uri": "tls://host:port"}."""
    data = request.get_json(silent=True) or {}
    uri = (data.get('uri') or '').strip()
    if not uri:
        return jsonify({'error': 'Missing "uri"'}), 400
    try:
        YggdrasilSocket().send_command('addPeer', {'uri': uri})
    except ConnectionError as e:
        return jsonify({'error': str(e)}), 503
    except ValueError as e:
        return jsonify({'error': str(e)}), 502
    persisted = persist_peer(uri, add=True)
    return jsonify({'status': 'peer_added', 'uri': uri, 'persisted': persisted})


@app.route('/api/peers', methods=['DELETE'])
def api_remove_peer():
    """Remove a peer at runtime (and from config). Body: {"uri": "..."}."""
    data = request.get_json(silent=True) or {}
    uri = (data.get('uri') or '').strip()
    if not uri:
        return jsonify({'error': 'Missing "uri"'}), 400
    try:
        YggdrasilSocket().send_command('removePeer', {'uri': uri})
    except ConnectionError as e:
        return jsonify({'error': str(e)}), 503
    except ValueError as e:
        return jsonify({'error': str(e)}), 502
    persisted = persist_peer(uri, add=False)
    return jsonify({'status': 'peer_removed', 'uri': uri, 'persisted': persisted})


def _qr_data_uri(data):
    """Render `data` as a PNG QR code and return it as a base64 data URI."""
    qr = qrcode.QRCode(
        version=1,
        error_correction=qrcode.constants.ERROR_CORRECT_L,
        box_size=10,
        border=4,
    )
    qr.add_data(data)
    qr.make(fit=True)
    img = qr.make_image(fill_color="black", back_color="white")
    buffered = BytesIO()
    img.save(buffered, format="PNG")
    img_base64 = base64.b64encode(buffered.getvalue()).decode('utf-8')
    return f'data:image/png;base64,{img_base64}'


@app.route('/api/invite')
def api_invite():
    """
    Generate a peering invite (QR + URI).

    The invite must point at the node's *public* underlay address and inbound
    port -- NOT its Yggdrasil overlay address, which is unreachable until you're
    already on the mesh.
    """
    ygg_address = ''
    try:
        ygg_address = YggdrasilSocket().send_command('getSelf').get('address', '')
    except (ConnectionError, ValueError):
        pass  # the overlay address is informational only

    host, source = detect_public_address()
    note = None
    if host:
        hostpart = f'[{host}]' if ':' in host else host
        peering_string = f'tls://{hostpart}:{PEER_LISTEN_PORT}'
        if source == 'auto-detected':
            note = ('Public address auto-detected. If this node is behind NAT, '
                    'forward the peering port or set PUBLIC_ADDRESS.')
    else:
        peering_string = f'tls://YOUR.PUBLIC.ADDRESS:{PEER_LISTEN_PORT}'
        note = ('Could not determine a public address. Replace the host with your '
                'node\'s reachable IP/hostname, or set the PUBLIC_ADDRESS env var.')

    return jsonify({
        'qr_code': _qr_data_uri(peering_string),
        'peering_string': peering_string,
        'address': host or '',
        'ygg_address': ygg_address,
        'source': source,
        'note': note,
    })


@app.route('/api/bootstrap', methods=['POST'])
def api_bootstrap():
    """
    "Magic button": fetch the public peer list, pick a few, add them at runtime
    via the admin socket, and persist them to config.
    """
    try:
        response = requests.get(PUBLIC_PEERS_URL, timeout=10)
        response.raise_for_status()
        peer_data = response.json()
    except requests.RequestException as e:
        return jsonify({'error': f'Failed to fetch public peers: {e}'}), 502

    preferred = ['us', 'united states', 'canada', 'europe', 'germany',
                 'france', 'uk', 'united kingdom', 'netherlands']

    def collect(filter_region):
        found = []
        for country, peers in peer_data.items():
            if filter_region and not any(r in country.lower() for r in preferred):
                continue
            # publicnodes.json maps country -> {uri: metadata}; iterating a dict
            # yields the URI strings. A list of URIs is also supported.
            for uri in peers:
                if isinstance(uri, str) and '://' in uri:
                    found.append(uri)
        return found

    available = collect(filter_region=True) or collect(filter_region=False)
    if not available:
        return jsonify({'error': 'No public peers available'}), 502

    selected = random.sample(available, min(3, len(available)))

    ygg = YggdrasilSocket()
    peers_added, failures = [], []
    for uri in selected:
        try:
            ygg.send_command('addPeer', {'uri': uri})
            persist_peer(uri, add=True)
            peers_added.append(uri)
        except (ConnectionError, ValueError) as e:
            failures.append({'uri': uri, 'error': str(e)})

    if not peers_added:
        return jsonify({'error': 'Failed to add any peers', 'failures': failures}), 502

    return jsonify({
        'status': 'bootstrapped',
        'peers_added': peers_added,
        'failures': failures,
    })


@app.route('/api/exit-node', methods=['GET'])
def api_exit_node_status():
    """Report whether this node is currently acting as an exit gateway."""
    return jsonify(exit_node.status())


@app.route('/api/exit-node', methods=['POST'])
def api_exit_node_set():
    """
    Enable/disable this node as an IPv6 exit gateway for the mesh.

    Body: {"enabled": true|false}. See backend/exit_node.py for what this does
    at the host networking level (IPv6 forwarding + NAT for the Yggdrasil range).
    """
    data = request.get_json(silent=True) or {}
    enabled = bool(data.get('enabled', False))
    try:
        if enabled:
            # When membership is enforced, scope the gateway to members so the
            # public mesh can't use this node as a free exit via FORWARD.
            net = network.load_state()
            sources = network.member_addresses(net) if net.get('enforcement') else None
            state = exit_node.enable(sources=sources or None)
        else:
            state = exit_node.disable()
        return jsonify({'status': 'exit_node_updated', **state})
    except exit_node.ExitNodeError as e:
        return jsonify({'error': str(e)}), 500


# =============================================================================
# DEVICE BOOK ("My Devices") + name resolution
# =============================================================================
@app.route('/api/devices', methods=['GET'])
def api_devices_list():
    """List known devices, annotated with live mesh reachability."""
    check = request.args.get('check', '1') != '0'
    return jsonify({'devices': devices.list_devices(check_online=check)})


@app.route('/api/devices', methods=['POST'])
def api_devices_add():
    """Add a device. Body: {"name": "...", "address": "200:...", "notes": "?"}."""
    data = request.get_json(silent=True) or {}
    try:
        record = devices.add_device(
            data.get('name', ''), data.get('address', ''), data.get('notes', ''))
        return jsonify({'status': 'device_added', 'device': record}), 201
    except devices.DeviceError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/devices', methods=['PUT'])
def api_devices_update():
    """Rename/re-note a device. Body: {"address","name?","notes?"}."""
    data = request.get_json(silent=True) or {}
    address = (data.get('address') or '').strip()
    if not address:
        return jsonify({'error': 'Missing "address"'}), 400
    try:
        record = devices.update_device(
            address, name=data.get('name'), notes=data.get('notes'))
        return jsonify({'status': 'device_updated', 'device': record})
    except devices.DeviceError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/devices', methods=['DELETE'])
def api_devices_remove():
    """Remove a device. Body: {"address": "200:..."}."""
    data = request.get_json(silent=True) or {}
    address = (data.get('address') or '').strip()
    if not address:
        return jsonify({'error': 'Missing "address"'}), 400
    removed = devices.remove_device(address)
    return jsonify({'status': 'device_removed' if removed else 'not_found',
                    'removed': removed})


@app.route('/api/devices/hosts')
def api_devices_hosts():
    """Return /etc/hosts-style entries for local name resolution (MagicDNS-lite)."""
    return jsonify({'hosts': devices.hosts_export()})


# =============================================================================
# CLIENT-SIDE EXIT NODE (route this node's traffic through another device)
# =============================================================================
@app.route('/api/client-exit', methods=['GET'])
def api_client_exit_status():
    """Report whether this node routes traffic through a remote exit node."""
    return jsonify(exit_node.client_status())


@app.route('/api/client-exit', methods=['POST'])
def api_client_exit_set():
    """
    Use (or stop using) a remote exit node.

    Body: {"enabled": true, "address": "200:...", "prefix": "::/0"} or
          {"enabled": false}.
    """
    data = request.get_json(silent=True) or {}
    enabled = bool(data.get('enabled', False))
    try:
        if enabled:
            address = (data.get('address') or '').strip()
            if not address:
                return jsonify({'error': 'Missing "address"'}), 400
            prefix = (data.get('prefix') or '::/0').strip()
            state = exit_node.use_exit_node(address, prefix=prefix)
        else:
            state = exit_node.clear_exit_node()
        return jsonify({'status': 'client_exit_updated', **state})
    except exit_node.ExitNodeError as e:
        return jsonify({'error': str(e)}), 500


# =============================================================================
# NETWORK MEMBERSHIP ("first device owns the network, others join")
# =============================================================================
@app.route('/api/network', methods=['GET'])
def api_network_status():
    """Membership status for the UI, plus live firewall enforcement state."""
    status = network.public_status()
    status['firewall'] = firewall.status()
    return jsonify(status)


@app.route('/api/network/create', methods=['POST'])
@require_admin
def api_network_create():
    """Create a new network and become its owner."""
    data = request.get_json(silent=True) or {}
    name = (data.get('name') or '').strip()
    try:
        address, key = get_self_identity()
    except (ConnectionError, ValueError) as e:
        return jsonify({'error': f'Could not read node identity: {e}'}), 503
    try:
        network.create_network(name or 'owner', address, key)
        return jsonify(network.public_status()), 201
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/invite', methods=['GET'])
@require_admin
def api_network_invite():
    """Owner-only: the payload a new device needs to request joining."""
    try:
        return jsonify(network.invite())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/join', methods=['POST'])
@require_admin
def api_network_join():
    """
    Member side: pin a network from an invite and send a join request to the
    owner over the mesh.
    """
    data = request.get_json(silent=True) or {}
    network_id = (data.get('network_id') or '').strip()
    owner_address = (data.get('owner_address') or '').strip()
    name = (data.get('name') or '').strip()
    if not network_id or not owner_address:
        return jsonify({'error': 'network_id and owner_address are required'}), 400
    try:
        address, key = get_self_identity()
    except (ConnectionError, ValueError) as e:
        return jsonify({'error': f'Could not read node identity: {e}'}), 503
    try:
        network.join(network_id, owner_address, name or 'device', address, key)
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400

    # Send the join request to the owner over the mesh.
    port = os.environ.get('PORT', '8080')
    try:
        resp = requests.post(
            f'http://[{owner_address}]:{port}/api/network/join-request',
            json={'name': name or 'device', 'ygg_address': address, 'node_key': key},
            timeout=10,
        )
        resp.raise_for_status()
    except requests.RequestException as e:
        return jsonify({'status': 'pinned',
                        'warning': f'Could not reach owner to request join: {e}'}), 202
    return jsonify({'status': 'requested', **network.public_status()})


@app.route('/api/network/join-request', methods=['POST'])
def api_network_join_request():
    """Mesh-reachable: the owner receives a join request and queues it."""
    data = request.get_json(silent=True) or {}
    try:
        return jsonify(network.add_join_request(
            (data.get('name') or 'device').strip(),
            (data.get('ygg_address') or '').strip(),
            (data.get('node_key') or '').strip(),
        ))
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/roster', methods=['GET'])
def api_network_roster():
    """Mesh-reachable: serve the signed roster for members to sync."""
    state = network.load_state()
    roster = state.get('roster')
    if not roster:
        return jsonify({'error': 'No roster available'}), 404
    return jsonify(roster)


@app.route('/api/network/approve', methods=['POST'])
@require_admin
def api_network_approve():
    """Owner-only: approve a pending join request."""
    data = request.get_json(silent=True) or {}
    node_key = (data.get('node_key') or '').strip()
    try:
        network.approve(node_key)
        reapply_enforcement()
        return jsonify(network.public_status())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/deny', methods=['POST'])
@require_admin
def api_network_deny():
    """Owner-only: drop a pending join request."""
    data = request.get_json(silent=True) or {}
    try:
        network.deny((data.get('node_key') or '').strip())
        return jsonify(network.public_status())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/revoke', methods=['POST'])
@require_admin
def api_network_revoke():
    """Owner-only: remove a member. Members drop it on next sync."""
    data = request.get_json(silent=True) or {}
    try:
        network.revoke((data.get('node_key') or '').strip())
        reapply_enforcement()
        return jsonify(network.public_status())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/sync', methods=['POST'])
@require_admin
def api_network_sync():
    """Member-only: pull the signed roster from the owner and apply it."""
    state = network.load_state()
    if state.get('role') != network.ROLE_MEMBER:
        return jsonify({'error': 'Only members sync'}), 400
    owner_address = state.get('owner_address')
    port = os.environ.get('PORT', '8080')
    try:
        resp = requests.get(
            f'http://[{owner_address}]:{port}/api/network/roster', timeout=10)
        resp.raise_for_status()
        roster = resp.json()
    except requests.RequestException as e:
        return jsonify({'error': f'Could not reach owner: {e}'}), 502
    try:
        network.apply_synced_roster(roster)
        reapply_enforcement()
        return jsonify(network.public_status())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/enforcement', methods=['POST'])
@require_admin
def api_network_enforcement():
    """Toggle the membership firewall (immediate, restart-independent)."""
    data = request.get_json(silent=True) or {}
    enabled = bool(data.get('enabled', False))
    state = network.load_state()
    if state.get('role') == network.ROLE_NONE:
        return jsonify({'error': 'Join or create a network first'}), 400
    try:
        if enabled:
            state['enforcement'] = True
            network.save_state(state)
            reapply_enforcement()
        else:
            state['enforcement'] = False
            network.save_state(state)
            firewall.clear()
    except (firewall.FirewallError, network.NetworkError) as e:
        return jsonify({'error': str(e)}), 500
    status = network.public_status()
    status['firewall'] = firewall.status()
    return jsonify(status)


@app.route('/api/network/private-mode', methods=['POST'])
@require_admin
def api_network_private_mode():
    """
    Toggle private-network mode: drop public peers and lock peering to member
    keys (closed enclave). Applies on node restart.
    """
    data = request.get_json(silent=True) or {}
    enabled = bool(data.get('enabled', False))
    state = network.load_state()
    if state.get('role') == network.ROLE_NONE:
        return jsonify({'error': 'Join or create a network first'}), 400
    member_keys = [m['node_key'] for m in (state.get('roster') or {}).get('members', [])
                   if m.get('node_key')]
    if not apply_private_mode(enabled, member_keys):
        return jsonify({'error': 'Could not update node config'}), 500
    state['private_mode'] = enabled
    network.save_state(state)
    return jsonify({'status': 'private_mode_updated', 'enabled': enabled,
                    'note': 'Applies on node restart; membership firewall is immediate.'})


@app.route('/api/network/export-key', methods=['GET'])
@local_only
def api_network_export_key():
    """Owner-only: export the network key for backup / a co-admin."""
    try:
        return jsonify(network.export_key())
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/import-key', methods=['POST'])
@local_only
def api_network_import_key():
    """Become a co-owner by importing the network key."""
    data = request.get_json(silent=True) or {}
    privkey = (data.get('network_privkey') or '').strip()
    name = (data.get('name') or 'admin').strip()
    if not privkey:
        return jsonify({'error': 'network_privkey is required'}), 400
    try:
        address, key = get_self_identity()
    except (ConnectionError, ValueError) as e:
        return jsonify({'error': f'Could not read node identity: {e}'}), 503
    try:
        network.import_key(privkey, name, address, key, roster=data.get('roster'))
        return jsonify(network.public_status()), 201
    except network.NetworkError as e:
        return jsonify({'error': str(e)}), 400


@app.route('/api/network/leave', methods=['POST'])
@require_admin
def api_network_leave():
    """Leave the network and tear down enforcement."""
    try:
        firewall.clear()
    except firewall.FirewallError:
        pass
    return jsonify(network.leave())


# =============================================================================
# REMOTE-ADMIN DEVICES (pair a phone to drive this node over the mesh)
#
# Enrollment and revocation are loopback-only: you authorize a device by being
# at the node once. A paired device then drives the operational endpoints above
# from its Yggdrasil address with a bearer token (see require_admin / admins.py).
# =============================================================================
@app.route('/api/admin/devices', methods=['GET'])
@local_only
def api_admin_devices_list():
    """List paired admin devices (never returns tokens)."""
    return jsonify({'devices': admins.list_devices()})


@app.route('/api/admin/devices', methods=['POST'])
@local_only
def api_admin_devices_add():
    """
    Authorize a new remote-admin device. Returns the token ONCE, plus a QR
    pairing payload. If `address` (the device's Yggdrasil address) is given the
    token is bound to it immediately; otherwise it is claim-on-first-use.
    """
    data = request.get_json(silent=True) or {}
    name = data.get('name') or 'device'
    address = (data.get('address') or '').strip() or None
    if address and not devices.is_ygg_address(address):
        return jsonify({'error': 'address must be a Yggdrasil address (0200::/7)'}), 400
    try:
        record, token = admins.add_device(name, bound_address=address)
    except admins.AdminError as e:
        return jsonify({'error': str(e)}), 500

    # Build a pairing payload the client can scan: where to reach this node over
    # the mesh, plus the token. The overlay address is informational if absent.
    ygg_address = ''
    try:
        ygg_address, _ = get_self_identity()
    except (ConnectionError, ValueError):
        pass
    port = os.environ.get('PORT', '8080')
    base_url = f'http://[{ygg_address}]:{port}' if ygg_address else ''
    pairing = json.dumps({'base_url': base_url, 'token': token}, separators=(',', ':'))

    admins.audit('admin_device_added', request.remote_addr, record['id'])
    return jsonify({
        'device': record,
        'token': token,
        'base_url': base_url,
        'pairing_qr': _qr_data_uri(pairing) if base_url else None,
        'note': 'Store this token now; it will not be shown again.',
    }), 201


@app.route('/api/admin/devices/<device_id>', methods=['DELETE'])
@local_only
def api_admin_devices_revoke(device_id):
    """Revoke a paired admin device. Immediate and local."""
    if admins.revoke_device(device_id):
        admins.audit('admin_device_revoked', request.remote_addr, device_id)
        return jsonify({'status': 'revoked', 'id': device_id})
    return jsonify({'error': 'No such device'}), 404


# =============================================================================
# STATIC FRONTEND (Next.js static export)
# =============================================================================
@app.route('/', defaults={'path': ''})
@app.route('/<path:path>')
def serve_frontend(path):
    """Serve the exported Next.js site, handling directory and client routes."""
    if not FRONTEND_BUILD_DIR.exists():
        return jsonify({'error': 'Frontend build not found'}), 500

    if path:
        candidate = FRONTEND_BUILD_DIR / path
        if candidate.is_file():
            return send_from_directory(FRONTEND_BUILD_DIR, path)
        index = FRONTEND_BUILD_DIR / path / 'index.html'
        if index.is_file():
            return send_from_directory(FRONTEND_BUILD_DIR, f'{path}/index.html')
        html = FRONTEND_BUILD_DIR / f'{path}.html'
        if html.is_file():
            return send_from_directory(FRONTEND_BUILD_DIR, f'{path}.html')

    return send_from_directory(FRONTEND_BUILD_DIR, 'index.html')


if __name__ == '__main__':
    port = int(os.environ.get('PORT', '8080'))
    if not FRONTEND_BUILD_DIR.exists():
        print(f"Warning: frontend build not found at {FRONTEND_BUILD_DIR}")
        print("Build it with: npm install && npm run build")

    print("Ratatoskr backend")
    print(f"  Frontend: {FRONTEND_BUILD_DIR}")
    print(f"  Socket:   {YGGDRASIL_SOCKET}")
    print(f"  Config:   {YGGDRASIL_CONFIG}")
    print(f"  Listening on http://0.0.0.0:{port}")
    app.run(host='0.0.0.0', port=port, threaded=True)
