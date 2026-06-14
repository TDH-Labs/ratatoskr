#!/usr/bin/env python3
"""
Test suite for the Ratatoskr backend.

Run from this directory with:  python -m pytest test_app.py -v
"""

import os
import json
import tempfile
from pathlib import Path as _Path
from unittest.mock import MagicMock, patch

import app
import exit_node
import devices
import network
import firewall
import admins


# =============================================================================
# Admin socket client
# =============================================================================
class TestYggdrasilSocket:
    def test_socket_not_found(self):
        ygg = app.YggdrasilSocket('/nonexistent/socket.sock')
        try:
            ygg.send_command('getSelf')
            assert False, "expected ConnectionError"
        except ConnectionError as e:
            assert 'not found' in str(e)

    @patch('app.socket.socket')
    @patch('app.os.path.exists', return_value=True)
    def test_request_uses_yggdrasil_protocol(self, _exists, mock_socket_class):
        """The request must be {"keepalive":..,"request":..}, NOT JSON-RPC."""
        mock_sock = MagicMock()
        mock_socket_class.return_value = mock_sock
        reply = {"status": "success", "response": {"address": "200:db8::1"}}
        mock_sock.recv.side_effect = [json.dumps(reply).encode(), b'']

        result = app.YggdrasilSocket('/tmp/x.sock').send_command('getSelf')

        sent = mock_sock.sendall.call_args[0][0].decode()
        payload = json.loads(sent)
        assert payload['request'] == 'getSelf'
        assert 'keepalive' in payload
        assert 'method' not in payload and 'jsonrpc' not in payload
        assert result['address'] == '200:db8::1'

    @patch('app.socket.socket')
    @patch('app.os.path.exists', return_value=True)
    def test_arguments_are_passed(self, _exists, mock_socket_class):
        mock_sock = MagicMock()
        mock_socket_class.return_value = mock_sock
        reply = {"status": "success", "response": {}}
        mock_sock.recv.side_effect = [json.dumps(reply).encode(), b'']

        app.YggdrasilSocket('/tmp/x.sock').send_command(
            'addPeer', {'uri': 'tls://example.com:9001'})

        payload = json.loads(mock_sock.sendall.call_args[0][0].decode())
        assert payload['arguments']['uri'] == 'tls://example.com:9001'

    @patch('app.socket.socket')
    @patch('app.os.path.exists', return_value=True)
    def test_error_status_raises(self, _exists, mock_socket_class):
        mock_sock = MagicMock()
        mock_socket_class.return_value = mock_sock
        reply = {"status": "error", "error": "boom"}
        mock_sock.recv.side_effect = [json.dumps(reply).encode(), b'']

        try:
            app.YggdrasilSocket('/tmp/x.sock').send_command('getSelf')
            assert False, "expected ValueError"
        except ValueError as e:
            assert 'boom' in str(e)


# =============================================================================
# Config persistence
# =============================================================================
class TestConfigManagement:
    def test_read_missing_config_returns_none(self):
        with patch('app.open', side_effect=FileNotFoundError):
            assert app.read_yggdrasil_config() is None

    def test_persist_peer_preserves_existing_keys(self):
        with tempfile.NamedTemporaryFile('w', suffix='.json', delete=False) as tmp:
            json.dump({'PrivateKey': 'secret', 'Peers': []}, tmp)
            path = tmp.name
        try:
            with patch('app.YGGDRASIL_CONFIG', path):
                assert app.persist_peer('tls://example.com:9001', add=True) is True
                with open(path) as f:
                    cfg = json.load(f)
                # The private key must NOT be clobbered.
                assert cfg['PrivateKey'] == 'secret'
                assert 'tls://example.com:9001' in cfg['Peers']
        finally:
            os.unlink(path)

    def test_persist_peer_no_config_is_safe(self):
        with patch('app.read_yggdrasil_config', return_value=None):
            assert app.persist_peer('tls://example.com:9001') is False


# =============================================================================
# Peer normalization
# =============================================================================
class TestNormalizePeer:
    def test_maps_byte_fields(self):
        raw = {'uri': 'tls://h:1', 'address': '201:db8::1', 'key': 'k',
               'bytes_recvd': 10, 'bytes_sent': 20, 'uptime': 5.5}
        out = app.normalize_peer(raw)
        assert out['bytes_recv'] == 10
        assert out['bytes_sent'] == 20
        assert out['address'] == '201:db8::1'


# =============================================================================
# API endpoints
# =============================================================================
class TestAPIEndpoints:
    def setup_method(self):
        app.app.config['TESTING'] = True
        self.client = app.app.test_client()

    def test_status(self):
        with patch('app.os.path.exists', return_value=False):
            resp = self.client.get('/api/status')
        assert resp.status_code == 200
        data = resp.get_json()
        assert data['backend_version'] == app.BACKEND_VERSION
        assert data['yggdrasil_socket'] == 'disconnected'

    @patch('app.YggdrasilSocket')
    def test_self_success(self, mock_cls):
        mock_cls.return_value.send_command.return_value = {
            'address': '200:db8::1', 'key': 'k', 'subnet': '300:db8::/64',
            'routing_entries': 3, 'build_version': '0.5.x',
        }
        resp = self.client.get('/api/self')
        assert resp.status_code == 200
        assert resp.get_json()['address'] == '200:db8::1'

    @patch('app.YggdrasilSocket')
    def test_self_connection_error(self, mock_cls):
        mock_cls.return_value.send_command.side_effect = ConnectionError("no socket")
        resp = self.client.get('/api/self')
        assert resp.status_code == 503

    @patch('app.YggdrasilSocket')
    def test_peers_normalized(self, mock_cls):
        mock_cls.return_value.send_command.return_value = {
            'peers': [{'uri': 'tls://h:1', 'address': '201:db8::2',
                       'bytes_recvd': 1, 'bytes_sent': 2}]
        }
        resp = self.client.get('/api/peers')
        assert resp.status_code == 200
        peer = resp.get_json()['peers'][0]
        assert peer['bytes_recv'] == 1 and peer['bytes_sent'] == 2

    @patch('app.persist_peer', return_value=True)
    @patch('app.YggdrasilSocket')
    def test_add_peer(self, mock_cls, _persist):
        mock_cls.return_value.send_command.return_value = {}
        resp = self.client.post('/api/peers', json={'uri': 'tls://example.com:9001'})
        assert resp.status_code == 200
        assert resp.get_json()['status'] == 'peer_added'

    def test_add_peer_requires_uri(self):
        resp = self.client.post('/api/peers', json={})
        assert resp.status_code == 400

    @patch('app.persist_peer', return_value=True)
    @patch('app.YggdrasilSocket')
    def test_remove_peer(self, mock_cls, _persist):
        mock_cls.return_value.send_command.return_value = {}
        resp = self.client.delete('/api/peers', json={'uri': 'tls://example.com:9001'})
        assert resp.status_code == 200
        assert resp.get_json()['status'] == 'peer_removed'

    @patch('app.persist_peer', return_value=True)
    @patch('app.YggdrasilSocket')
    @patch('app.requests.get')
    def test_bootstrap(self, mock_get, mock_cls, _persist):
        mock_get.return_value = MagicMock(
            raise_for_status=lambda: None,
            json=lambda: {
                'United States': {
                    'tls://a.example:9001': {'up': True},
                    'tls://b.example:9001': {'up': True},
                    'tls://c.example:9001': {'up': True},
                    'tls://d.example:9001': {'up': True},
                }
            },
        )
        mock_cls.return_value.send_command.return_value = {}
        resp = self.client.post('/api/bootstrap')
        assert resp.status_code == 200
        data = resp.get_json()
        assert data['status'] == 'bootstrapped'
        assert 1 <= len(data['peers_added']) <= 3

    @patch('app.YggdrasilSocket')
    @patch.dict(os.environ, {'PUBLIC_ADDRESS': '203.0.113.5'})
    def test_invite_uses_public_address(self, mock_cls):
        # Reload module-level constant from the patched environment.
        with patch('app.PUBLIC_ADDRESS', '203.0.113.5'):
            mock_cls.return_value.send_command.return_value = {'address': '200:db8::1'}
            resp = self.client.get('/api/invite')
        assert resp.status_code == 200
        data = resp.get_json()
        assert data['peering_string'] == 'tls://203.0.113.5:9001'
        assert data['ygg_address'] == '200:db8::1'

    @patch('app.exit_node.status', return_value={'enabled': False, 'forwarding': False,
            'interface': 'ygg0', 'advertised_prefix': '::/0', 'saved_intent': False})
    def test_exit_node_status(self, _status):
        resp = self.client.get('/api/exit-node')
        assert resp.status_code == 200
        assert resp.get_json()['enabled'] is False

    @patch('app.exit_node.enable', return_value={'enabled': True, 'forwarding': True,
            'interface': 'ygg0', 'advertised_prefix': '::/0', 'saved_intent': True})
    def test_exit_node_enable(self, _enable):
        resp = self.client.post('/api/exit-node', json={'enabled': True})
        assert resp.status_code == 200
        data = resp.get_json()
        assert data['status'] == 'exit_node_updated' and data['enabled'] is True


# =============================================================================
# Exit-node module
# =============================================================================
class TestExitNode:
    @patch('exit_node._ip6tables')
    def test_enable_sets_forwarding_and_rules(self, mock_ipt):
        # rule_present (-C) returns non-zero first (absent), so -A is issued.
        mock_ipt.return_value = MagicMock(returncode=1)
        with tempfile.NamedTemporaryFile('w', delete=False) as fwd, \
             tempfile.NamedTemporaryFile('w', delete=False) as state:
            fwd_path, state_path = fwd.name, state.name
        try:
            with patch('exit_node.FORWARDING_SYSCTL', fwd_path), \
                 patch('exit_node.STATE_FILE', state_path):
                exit_node.enable()
                with open(fwd_path) as f:
                    assert f.read().strip() == '1'
                # An append (-A) was issued for each of the three rules.
                appends = [c for c in mock_ipt.call_args_list if '-A' in c[0][0]]
                assert len(appends) == 3
        finally:
            os.unlink(fwd_path)
            os.unlink(state_path)

    @patch('exit_node._ip6tables')
    def test_enable_scoped_to_members(self, mock_ipt):
        # Two member sources -> one NAT + one FORWARD-in rule each, plus the
        # single established-return rule = 5 appends; and status is scoped.
        mock_ipt.return_value = MagicMock(returncode=1)
        with tempfile.NamedTemporaryFile('w', delete=False) as fwd, \
             tempfile.NamedTemporaryFile('w', delete=False) as state:
            fwd_path, state_path = fwd.name, state.name
        try:
            with patch('exit_node.FORWARDING_SYSCTL', fwd_path), \
                 patch('exit_node.STATE_FILE', state_path):
                result = exit_node.enable(sources=['200:1::1', '200:2::2'])
                appends = [c for c in mock_ipt.call_args_list if '-A' in c[0][0]]
                assert len(appends) == 5
                assert result['scoped_to_members'] is True
        finally:
            os.unlink(fwd_path)
            os.unlink(state_path)

    @patch('exit_node._ip6tables')
    def test_state_merge_preserves_client_exit(self, mock_ipt):
        # Enabling the gateway must not clobber a stored client-exit selection.
        mock_ipt.return_value = MagicMock(returncode=1)
        with tempfile.NamedTemporaryFile('w', delete=False) as fwd, \
             tempfile.NamedTemporaryFile('w', delete=False) as state:
            fwd_path, state_path = fwd.name, state.name
        try:
            with patch('exit_node.FORWARDING_SYSCTL', fwd_path), \
                 patch('exit_node.STATE_FILE', state_path):
                exit_node._save_client_state({'address': '200:9::9', 'prefix': '::/0'})
                exit_node.enable()
                assert exit_node._saved_client_state()['address'] == '200:9::9'
        finally:
            os.unlink(fwd_path)
            os.unlink(state_path)

    @patch('exit_node._ip6tables')
    def test_disable_clears_forwarding(self, mock_ipt):
        # -C returns absent so the -D loop runs zero times; forwarding -> 0.
        mock_ipt.return_value = MagicMock(returncode=1)
        with tempfile.NamedTemporaryFile('w', delete=False) as fwd, \
             tempfile.NamedTemporaryFile('w', delete=False) as state:
            fwd_path, state_path = fwd.name, state.name
        try:
            with patch('exit_node.FORWARDING_SYSCTL', fwd_path), \
                 patch('exit_node.STATE_FILE', state_path):
                exit_node.disable()
                with open(fwd_path) as f:
                    assert f.read().strip() == '0'
        finally:
            os.unlink(fwd_path)
            os.unlink(state_path)


# =============================================================================
# Client-side exit node
# =============================================================================
class TestClientExit:
    @patch('exit_node._ip')
    def test_use_exit_node_adds_route(self, mock_ip):
        mock_ip.return_value = MagicMock(returncode=0, stdout='via 200:db8::9 dev ygg0')
        with tempfile.NamedTemporaryFile('w', delete=False) as state:
            state_path = state.name
        try:
            with patch('exit_node.STATE_FILE', state_path):
                result = exit_node.use_exit_node('200:db8::9')
                # A `route replace` must have been issued via the exit address.
                args = mock_ip.call_args_list[0][0][0]
                assert 'replace' in args and 'via' in args and '200:db8::9' in args
                assert result['enabled'] is True
                assert result['exit_address'] == '200:db8::9'
        finally:
            os.unlink(state_path)

    @patch('exit_node._ip')
    def test_use_exit_node_requires_address(self, _mock_ip):
        try:
            exit_node.use_exit_node('')
            assert False, "expected ExitNodeError"
        except exit_node.ExitNodeError:
            pass


# =============================================================================
# Device book
# =============================================================================
class TestDevices:
    def _tmp(self):
        fd = tempfile.NamedTemporaryFile('w', suffix='.json', delete=False)
        fd.close()
        os.unlink(fd.name)  # start with a missing file
        return fd.name

    def test_is_ygg_address(self):
        assert devices.is_ygg_address('200:1234::1') is True
        assert devices.is_ygg_address('2001:db8::1') is False  # not in 0200::/7
        assert devices.is_ygg_address('not-an-address') is False

    def test_add_validates_and_persists(self):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                rec = devices.add_device('laptop', '200:1234::1', 'home')
                assert rec['name'] == 'laptop'
                listed = devices.list_devices(check_online=False)
                assert len(listed) == 1 and listed[0]['address'] == '200:1234::1'
        finally:
            os.path.exists(path) and os.unlink(path)

    def test_add_rejects_non_ygg_address(self):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                try:
                    devices.add_device('x', '2001:db8::1')
                    assert False, "expected DeviceError"
                except devices.DeviceError:
                    pass
        finally:
            os.path.exists(path) and os.unlink(path)

    def test_add_rejects_duplicate(self):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                devices.add_device('a', '200:1234::1')
                try:
                    devices.add_device('b', '200:1234::1')
                    assert False, "expected duplicate DeviceError"
                except devices.DeviceError:
                    pass
        finally:
            os.path.exists(path) and os.unlink(path)

    def test_remove(self):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                devices.add_device('a', '200:1234::1')
                assert devices.remove_device('200:1234::1') is True
                assert devices.remove_device('200:1234::1') is False
        finally:
            os.path.exists(path) and os.unlink(path)

    @patch('devices._ping', return_value=(True, 1.5))
    def test_list_annotates_online(self, _ping):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                devices.add_device('a', '200:1234::1')
                listed = devices.list_devices(check_online=True)
                assert listed[0]['online'] is True
                assert listed[0]['latency_ms'] == 1.5
        finally:
            os.path.exists(path) and os.unlink(path)

    def test_hosts_export(self):
        path = self._tmp()
        try:
            with patch('devices.DEVICES_FILE', path):
                devices.add_device('My Laptop', '200:1234::1')
                hosts = devices.hosts_export()
                assert '200:1234::1' in hosts
                assert 'my-laptop' in hosts  # spaced/lowercased host label
        finally:
            os.path.exists(path) and os.unlink(path)


class TestDeviceEndpoints:
    def setup_method(self):
        app.app.config['TESTING'] = True
        self.client = app.app.test_client()

    @patch('app.devices.add_device', return_value={'name': 'a', 'address': '200:1234::1',
            'notes': '', 'added': 'now'})
    def test_add_endpoint(self, _add):
        resp = self.client.post('/api/devices', json={'name': 'a', 'address': '200:1234::1'})
        assert resp.status_code == 201
        assert resp.get_json()['device']['address'] == '200:1234::1'

    @patch('app.devices.add_device', side_effect=devices.DeviceError('bad'))
    def test_add_endpoint_validation_error(self, _add):
        resp = self.client.post('/api/devices', json={'name': 'a', 'address': 'x'})
        assert resp.status_code == 400

    @patch('app.devices.list_devices', return_value=[])
    def test_list_endpoint(self, _list):
        resp = self.client.get('/api/devices')
        assert resp.status_code == 200
        assert resp.get_json()['devices'] == []

    @patch('app.exit_node.use_exit_node', return_value={'enabled': True,
            'exit_address': '200:1234::1', 'prefix': '::/0', 'interface': 'ygg0'})
    def test_client_exit_enable(self, _use):
        resp = self.client.post('/api/client-exit',
                                json={'enabled': True, 'address': '200:1234::1'})
        assert resp.status_code == 200
        assert resp.get_json()['enabled'] is True

    def test_client_exit_enable_requires_address(self):
        resp = self.client.post('/api/client-exit', json={'enabled': True})
        assert resp.status_code == 400


# =============================================================================
# Network membership (network.py)
# =============================================================================
import contextlib


@contextlib.contextmanager
def _net_state():
    """Run with an isolated, temporary network state file."""
    fd = tempfile.NamedTemporaryFile('w', suffix='.json', delete=False)
    fd.close()
    os.unlink(fd.name)
    try:
        with patch('network.STATE_FILE', fd.name):
            yield fd.name
    finally:
        if os.path.exists(fd.name):
            os.unlink(fd.name)


@contextlib.contextmanager
def _admin_state():
    """Run with isolated, temporary admin-token + audit state files."""
    with tempfile.TemporaryDirectory() as d:
        with patch('admins.STATE_FILE', os.path.join(d, 'admins.json')), \
             patch('admins.AUDIT_FILE', os.path.join(d, 'audit.log')):
            yield d


class TestNetworkMembership:
    def test_create_makes_owner_with_signed_roster(self):
        with _net_state():
            state = network.create_network('owner', '200:1111::1', 'aabb')
            assert state['role'] == network.ROLE_OWNER
            assert network.verify_roster(state['roster'], state['network_id']) is True
            assert state['roster']['version'] == 1

    def test_cannot_create_twice(self):
        with _net_state():
            network.create_network('owner', '200:1111::1', 'aabb')
            try:
                network.create_network('owner', '200:1111::1', 'aabb')
                assert False, "expected NetworkError"
            except network.NetworkError:
                pass

    def test_approve_adds_member_and_bumps_version(self):
        with _net_state():
            network.create_network('owner', '200:1111::1', 'aabb')
            network.add_join_request('phone', '200:2222::2', 'ccdd')
            state = network.approve('ccdd')
            assert state['roster']['version'] == 2
            assert '200:2222::2' in network.member_addresses(state)
            assert network.verify_roster(state['roster'], state['network_id']) is True

    def test_revoke_removes_member(self):
        with _net_state():
            network.create_network('owner', '200:1111::1', 'aabb')
            network.add_join_request('phone', '200:2222::2', 'ccdd')
            network.approve('ccdd')
            state = network.revoke('ccdd')
            assert '200:2222::2' not in network.member_addresses(state)

    def test_owner_cannot_revoke_self(self):
        with _net_state():
            network.create_network('owner', '200:1111::1', 'aabb')
            try:
                network.revoke('aabb')
                assert False, "expected NetworkError"
            except network.NetworkError:
                pass

    def test_roster_tampering_is_rejected(self):
        with _net_state():
            state = network.create_network('owner', '200:1111::1', 'aabb')
            roster = dict(state['roster'])
            roster['members'] = roster['members'] + [
                {'name': 'rogue', 'ygg_address': '200:9999::9', 'node_key': 'ffff'}]
            # Signature no longer matches the modified body.
            assert network.verify_roster(roster, state['network_id']) is False

    def test_member_rejects_wrong_network_key(self):
        with _net_state():
            state = network.create_network('owner', '200:1111::1', 'aabb')
            other = network.SigningKey.generate().verify_key.encode(
                encoder=network.HexEncoder).decode()
            assert network.verify_roster(state['roster'], other) is False

    def test_export_import_roundtrip(self):
        with _net_state():
            owner = network.create_network('owner', '200:1111::1', 'aabb')
            exported = network.export_key()
        # A second device imports the key and becomes a co-owner of the same net.
        with _net_state():
            imported = network.import_key(
                exported['network_privkey'], 'admin2', '200:3333::3', 'eeff',
                roster=exported['roster'])
            assert imported['network_id'] == owner['network_id']
            assert imported['role'] == network.ROLE_OWNER

    def test_member_sync_rejects_older_version(self):
        with _net_state():
            owner = network.create_network('owner', '200:1111::1', 'aabb')
            network.add_join_request('phone', '200:2222::2', 'ccdd')
            v2 = network.approve('ccdd')['roster']
            v1 = owner['roster']
        with _net_state():
            network.join(owner['network_id'], '200:1111::1', 'phone', '200:2222::2', 'ccdd')
            network.apply_synced_roster(v2)
            try:
                network.apply_synced_roster(v1)  # older version
                assert False, "expected NetworkError"
            except network.NetworkError:
                pass


class TestFirewall:
    @patch('firewall._ip6')
    def test_apply_builds_member_chain(self, mock_ip6):
        # Pretend the chain/jump don't exist yet so apply creates them.
        mock_ip6.return_value = MagicMock(returncode=1)
        firewall.apply(['200:1111::1', '200:2222::2'], 8080)
        calls = [c[0][0] for c in mock_ip6.call_args_list]
        # A DROP terminator and an ACCEPT per member address must be present.
        assert any('DROP' in c for c in calls)
        member_accepts = [c for c in calls if '-s' in c and 'ACCEPT' in c]
        assert len(member_accepts) == 2
        # The Commander port stays open for join/roster sync.
        assert any('--dport' in c and '8080' in c for c in calls)

    @patch('firewall._ip6')
    def test_clear_removes_chain(self, mock_ip6):
        mock_ip6.return_value = MagicMock(returncode=0)  # jump + chain present
        firewall.clear()
        calls = [c[0][0] for c in mock_ip6.call_args_list]
        assert any('-X' in c for c in calls)  # chain deleted


class TestNetworkEndpoints:
    def setup_method(self):
        app.app.config['TESTING'] = True
        self.client = app.app.test_client()

    def test_management_endpoint_rejects_mesh_caller_without_token(self):
        # A mesh caller with no admin token is refused (401, not honored).
        with _admin_state():
            resp = self.client.post('/api/network/create', json={'name': 'x'},
                                    environ_base={'REMOTE_ADDR': '200:2222::2'})
            assert resp.status_code == 401

    def test_management_endpoint_rejects_non_mesh_caller(self):
        # A non-loopback, non-mesh (e.g. LAN) caller is refused outright (403),
        # even if they were to present a token: management is never served off
        # the mesh.
        resp = self.client.post('/api/network/create', json={'name': 'x'},
                                environ_base={'REMOTE_ADDR': '192.168.1.50'})
        assert resp.status_code == 403

    def test_key_export_stays_loopback_only(self):
        # The trust anchor is never reachable off loopback, token or not.
        with _admin_state():
            rec, token = admins.add_device('phone', bound_address='200:2222::2')
            resp = self.client.get('/api/network/export-key',
                                   headers={'Authorization': f'Bearer {token}'},
                                   environ_base={'REMOTE_ADDR': '200:2222::2'})
            assert resp.status_code == 403

    def test_join_request_is_mesh_reachable(self):
        # Mesh-reachable endpoint should not be blocked by the loopback guard
        # (it returns 400 here only because no network exists yet).
        with _net_state():
            resp = self.client.post('/api/network/join-request',
                                    json={'name': 'p', 'ygg_address': '200:2::2', 'node_key': 'z'},
                                    environ_base={'REMOTE_ADDR': '200:2222::2'})
            assert resp.status_code == 400  # not 403

    @patch('app.YggdrasilSocket')
    def test_create_flow(self, mock_cls):
        mock_cls.return_value.send_command.return_value = {
            'address': '200:1111::1', 'key': 'aabb'}
        with _net_state():
            resp = self.client.post('/api/network/create', json={'name': 'owner'})
            assert resp.status_code == 201
            assert resp.get_json()['role'] == 'owner'


class TestStaticAndPWAServing:
    """The Flask app also serves the static export, including PWA assets.

    The service worker must be reachable at the root scope (/sw.js) with a
    JavaScript MIME type, and the manifest must be served as
    application/manifest+json, or installability/offline support break.
    """

    def setup_method(self):
        app.app.config['TESTING'] = True
        self.client = app.app.test_client()

    def _build_dir(self, tmp):
        root = os.path.join(tmp, 'out')
        os.makedirs(os.path.join(root, 'icons'))
        with open(os.path.join(root, 'index.html'), 'w') as f:
            f.write('<!doctype html><title>Ratatoskr</title>')
        with open(os.path.join(root, 'sw.js'), 'w') as f:
            f.write('// service worker')
        with open(os.path.join(root, 'manifest.webmanifest'), 'w') as f:
            f.write('{"name": "Ratatoskr"}')
        with open(os.path.join(root, 'icons', 'icon-192.png'), 'wb') as f:
            f.write(b'\x89PNG\r\n')
        return root

    def test_service_worker_served_at_root_scope_as_js(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch('app.FRONTEND_BUILD_DIR', _Path(self._build_dir(tmp))):
                resp = self.client.get('/sw.js')
                assert resp.status_code == 200
                assert 'javascript' in resp.headers['Content-Type']

    def test_manifest_served_with_manifest_mimetype(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch('app.FRONTEND_BUILD_DIR', _Path(self._build_dir(tmp))):
                resp = self.client.get('/manifest.webmanifest')
                assert resp.status_code == 200
                assert resp.headers['Content-Type'].startswith('application/manifest+json')

    def test_icon_asset_served(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch('app.FRONTEND_BUILD_DIR', _Path(self._build_dir(tmp))):
                resp = self.client.get('/icons/icon-192.png')
                assert resp.status_code == 200

    def test_client_route_falls_back_to_index(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch('app.FRONTEND_BUILD_DIR', _Path(self._build_dir(tmp))):
                resp = self.client.get('/peers')
                assert resp.status_code == 200
                assert b'Ratatoskr' in resp.data


class TestAdminTokens:
    """Unit tests for the admins module (token lifecycle + verification)."""

    def test_add_returns_token_once_and_stores_only_hash(self):
        with _admin_state():
            rec, token = admins.add_device('phone', bound_address='200:2222::2')
            assert token.startswith('rk_')
            assert rec['bound_address'] == '200:2222::2'
            # Stored state must not contain the plaintext token.
            stored = admins.load_state()['admins'][0]
            assert 'token' not in stored
            assert stored['token_sha256'] != token

    def test_verify_accepts_bound_address_only(self):
        with _admin_state():
            _, token = admins.add_device('phone', bound_address='200:2222::2')
            assert admins.verify(token, '200:2222::2') is not None
            # Same token from a different mesh address is rejected.
            assert admins.verify(token, '200:3333::3') is None

    def test_verify_rejects_wrong_and_empty_token(self):
        with _admin_state():
            admins.add_device('phone', bound_address='200:2222::2')
            assert admins.verify('rk_nope', '200:2222::2') is None
            assert admins.verify('', '200:2222::2') is None

    def test_claim_on_first_use_binds_then_enforces(self):
        with _admin_state():
            _, token = admins.add_device('phone', bound_address=None)
            # First use from a mesh address claims (binds) the token.
            assert admins.verify(token, '200:4444::4') is not None
            assert admins.load_state()['admins'][0]['bound_address'] == '200:4444::4'
            # Now it is pinned: a different address is rejected.
            assert admins.verify(token, '200:5555::5') is None

    def test_expired_token_rejected(self):
        with _admin_state():
            _, token = admins.add_device('phone', bound_address='200:2222::2',
                                         ttl_days=0)
            # Force an already-past expiry.
            state = admins.load_state()
            state['admins'][0]['expires'] = '2000-01-01T00:00:00+00:00'
            admins.save_state(state)
            assert admins.verify(token, '200:2222::2') is None

    def test_revoke_is_immediate(self):
        with _admin_state():
            rec, token = admins.add_device('phone', bound_address='200:2222::2')
            assert admins.verify(token, '200:2222::2') is not None
            assert admins.revoke_device(rec['id']) is True
            assert admins.verify(token, '200:2222::2') is None
            assert admins.revoke_device(rec['id']) is False  # already gone


class TestAdminEndpoints:
    """Integration tests for the require_admin gate + admin-device endpoints."""

    def setup_method(self):
        app.app.config['TESTING'] = True
        self.client = app.app.test_client()

    def test_enrollment_is_loopback_only(self):
        with _admin_state():
            resp = self.client.post('/api/admin/devices', json={'name': 'x'},
                                    environ_base={'REMOTE_ADDR': '200:2222::2'})
            assert resp.status_code == 403

    def test_enroll_then_admin_over_mesh(self):
        with _admin_state(), _net_state():
            # Owner enrolls a phone locally (loopback), bound to its address.
            resp = self.client.post('/api/admin/devices',
                                    json={'name': 'phone', 'address': '200:2222::2'})
            assert resp.status_code == 201
            body = resp.get_json()
            token = body['token']
            assert token.startswith('rk_')
            assert body['device']['claimed'] is True

            # The phone drives an operational endpoint over the mesh with the token.
            with patch('app.YggdrasilSocket') as mock_cls:
                mock_cls.return_value.send_command.return_value = {
                    'address': '200:1111::1', 'key': 'aabb'}
                resp = self.client.post(
                    '/api/network/create', json={'name': 'owner'},
                    headers={'Authorization': f'Bearer {token}'},
                    environ_base={'REMOTE_ADDR': '200:2222::2'})
                assert resp.status_code == 201

    def test_admin_token_rejected_from_other_address(self):
        with _admin_state(), _net_state():
            resp = self.client.post('/api/admin/devices',
                                    json={'name': 'phone', 'address': '200:2222::2'})
            token = resp.get_json()['token']
            # Valid token, but presented from a different mesh address -> 401.
            resp = self.client.post(
                '/api/network/enforcement', json={'enabled': False},
                headers={'Authorization': f'Bearer {token}'},
                environ_base={'REMOTE_ADDR': '200:9999::9'})
            assert resp.status_code == 401

    def test_list_never_leaks_token(self):
        with _admin_state():
            self.client.post('/api/admin/devices',
                             json={'name': 'phone', 'address': '200:2222::2'})
            resp = self.client.get('/api/admin/devices')
            assert resp.status_code == 200
            devs = resp.get_json()['devices']
            assert len(devs) == 1
            assert 'token' not in devs[0] and 'token_sha256' not in devs[0]

    def test_revoke_endpoint(self):
        with _admin_state():
            rec = self.client.post('/api/admin/devices',
                                   json={'name': 'phone', 'address': '200:2222::2'}
                                   ).get_json()['device']
            resp = self.client.delete(f'/api/admin/devices/{rec["id"]}')
            assert resp.status_code == 200
            resp = self.client.delete(f'/api/admin/devices/{rec["id"]}')
            assert resp.status_code == 404
