# Ratatoskr - API Documentation

## Overview

The backend exposes a small REST API and serves the static frontend. All API
endpoints return JSON.

**Base URL**: `http://localhost:8080/api`

---

## Request requirements

### `Content-Type: application/json` is required on every write

**Breaking change.** Any request with a state-changing method (`POST`, `PUT`,
`DELETE`) must send `Content-Type: application/json`. Anything else — including
sending no content type at all — is rejected with **415 Unsupported Media
Type**, before the handler runs:

```json
{ "error": "Content-Type must be \"application/json\"" }
```

This is not pedantry, it is the control that closes a real CSRF hole. Loopback
callers are trusted with no token (see below), and a browser is a confused
deputy on loopback: any page the operator visits can issue a cross-origin
request to `http://127.0.0.1:8080`. With a CORS-*safelisted* content type
(`text/plain`, `application/x-www-form-urlencoded`, `multipart/form-data`) the
browser sends it with **no preflight**, so the side effect lands even though
CORS forbids reading the response — `POST /api/client-exit` would route the
victim's traffic through an attacker's node. Requiring `application/json`
forces a preflight, which the (same-origin by default) CORS layer refuses.

Scripted clients must send the header:

```bash
curl -X POST http://localhost:8080/api/exit-node \
  -H 'Content-Type: application/json' \
  -d '{"enabled": true}'
```

Reads (`GET`/`HEAD`) are unaffected.

### Cross-site writes are refused

A state-changing request carrying `Sec-Fetch-Site: cross-site` or `same-site`
and **no** bearer token is rejected with **403**. Requests that carry an
`Authorization: Bearer` token are exempt — a bearer token is a non-ambient
credential a cross-site attacker can neither read nor forge — so the opt-in
cross-origin remote-control flow (`RATATOSKR_CORS_ORIGINS=*`) still works.

### Two listeners

The backend binds **two** ports:

| Port | Env | Serves |
|---|---|---|
| `8080` | `PORT` / `LISTEN_ADDR` | everything — the API and the static frontend |
| `8081` | `JOIN_PORT` / `JOIN_LISTEN_ADDR` | **only** `POST /api/network/join-request` |

This split exists so membership enforcement can actually protect the control
plane. A device that hasn't joined yet is by definition not a member, but it
still has to reach `join-request` to ask — and nftables cannot match an HTTP
path, so while both lived on one port that port had to stay open to the entire
mesh and enforcement protected nothing on it. Now the firewall opens the join
port and leaves `8080` with no rule of its own: members reach it via their own
source-address accept, and everyone else hits the terminal drop.

`join-request` is *also* still routed on `8080`, for loopback callers and for
joiners talking to an older node that has no second listener; a joining node
tries the join port first and falls back. Under enforcement only the join port
is reachable by a non-member.

### Who may call what

| Guard | Who passes | Applies to |
|---|---|---|
| open | anyone who can reach the port | `GET /api/status`, `GET /api/network` (non-sensitive fields only), `POST /api/network/join-request` |
| membership | loopback, or a mesh source address already in the roster | `GET /api/network/roster`, the member detail in `GET /api/network` |
| `requireAdmin` | loopback, **or** a Yggdrasil (`0200::/7`) source address presenting a bearer token bound to that address | everything else — peers, bootstrap, exit-node, client-exit, devices, `GET /api/self`, `GET /api/invite`, all `/api/network/*` mutations |
| `localOnly` | loopback only | network key export/import, remote-admin device enrollment/revocation |

`GET /api/self` and `GET /api/invite` are **admin-gated** — they disclose the
node's public key/subnet/routing entries and its real public underlay IP
respectively, which no anonymous mesh caller should be handed.

---

## Endpoints

### 1. Health Check

**GET** `/api/status`

```json
{
  "status": "ok",
  "yggdrasil_socket": "connected",
  "socket_path": "/var/run/yggdrasil/yggdrasil.sock",
  "socket_exists": true,
  "socket_responsive": true,
  "backend_version": "0.3.0"
}
```

`socket_responsive` is `true` only if a `getSelf` admin call actually succeeds.

`socket_path` is returned **only to loopback callers** — it describes the host
filesystem layout, which an anonymous caller on the mesh has no business
learning. Every other field is returned to everyone; this endpoint stays open
as a health check.

---

### 2. Get Node Information

**GET** `/api/self`

```json
{
  "address": "200:1234:5678:90ab:cdef:1234:5678:90ab",
  "key": "<node ed25519 public key, hex>",
  "subnet": "300:1234:5678:90ab::/64",
  "routing_entries": 3,
  "build_name": "yggdrasil",
  "build_version": "0.5.x"
}
```

> Note: Yggdrasil 0.4+ removed tree `coords` from `getSelf`; `routing_entries`
> is reported instead.

**Status:** `200` ok · `503` socket unreachable · `502` node returned an error.

---

### 3. List Peers

**GET** `/api/peers`

```json
{
  "peers": [
    {
      "uri": "tls://example.com:9001",
      "address": "201:abcd::1",
      "key": "peer_key_123",
      "port": 1,
      "up": true,
      "inbound": false,
      "uptime": 3600,
      "bytes_sent": 1024,
      "bytes_recv": 2048,
      "latency_ms": 1.2
    }
  ]
}
```

Fields are normalized from the admin socket (`bytes_recvd` → `bytes_recv`, etc.).

---

### 4. Add Peer

**POST** `/api/peers`  ·  body `{"uri": "tls://example.com:9001"}`

Adds the peer immediately via the admin socket (`addPeer`) and persists it to
the on-disk config so it survives restarts.

```json
{ "status": "peer_added", "uri": "tls://example.com:9001", "persisted": true }
```

**Status:** `200` ok · `400` missing uri · `503`/`502` socket error.

### 5. Remove Peer

**DELETE** `/api/peers`  ·  body `{"uri": "tls://example.com:9001"}`

Removes the peer via `removePeer` and from the config.

```json
{ "status": "peer_removed", "uri": "tls://example.com:9001", "persisted": true }
```

---

### 6. Generate Peering Invite

**GET** `/api/invite`

Generates a QR code + URI pointing at the node's **public underlay address**
and inbound port — not the Yggdrasil overlay address, which is unreachable
before you're on the mesh.

```json
{
  "qr_code": "data:image/png;base64,iVBORw0KGgo...",
  "peering_string": "tls://203.0.113.5:9001",
  "address": "203.0.113.5",
  "ygg_address": "200:1234::1",
  "source": "configured",
  "note": null
}
```

The public address is taken from the `PUBLIC_ADDRESS` env var, or auto-detected
at runtime if unset. If neither yields an address, a placeholder is returned
with a `note` explaining what to set. Nothing is ever hardcoded.

---

### 7. Bootstrap with Public Peers

**POST** `/api/bootstrap`

1. Fetches the public peer list (`PUBLIC_PEERS_URL`).
2. Picks up to 3 peers, preferring US/EU regions.
3. Adds each at runtime via `addPeer` and persists to config.

```json
{
  "status": "bootstrapped",
  "peers_added": ["tls://a.example:9001", "tls://b.example:9001"],
  "failures": []
}
```

**Status:** `200` ok · `502` could not fetch peers / none could be added.

---

### 8. Exit Node (IPv6 Gateway)

**GET** `/api/exit-node` — current status:

```json
{
  "enabled": true,
  "forwarding": true,
  "interface": "ygg0",
  "advertised_prefix": "::/0 (configure on client nodes)",
  "saved_intent": true
}
```

**POST** `/api/exit-node` · body `{"enabled": true}` — enable/disable:

```json
{ "status": "exit_node_updated", "enabled": true, "forwarding": true,
  "interface": "ygg0", "advertised_prefix": "::/0 (configure on client nodes)",
  "saved_intent": true }
```

**How it works (modern, post-`TunnelRouting`):** Yggdrasil removed the
`TunnelRouting` config in v0.4, so exiting is done at the host networking
layer. Enabling turns on IPv6 forwarding and adds ip6tables rules that
masquerade (NAT) traffic from the Yggdrasil range (`0200::/7`) out a
non-Yggdrasil interface. Disabling removes those rules and turns forwarding
off. This requires the container to run with host networking and the
`NET_ADMIN` capability. IPv6 only; clients opt in by routing `::/0` (or a
chosen prefix) to this node's Yggdrasil address.

**Status:** `200` ok · `500` host networking change failed (e.g. missing
`NET_ADMIN`, no `ip6tables`).

---

### 9. Device Book ("My Devices")

A node-local address book of the machines you connect to — the sovereign
analogue of Tailscale's device list / MagicDNS. There is no central registry;
it lives only on this node.

**GET** `/api/devices` (add `?check=0` to skip reachability probes)

```json
{
  "devices": [
    {
      "name": "laptop",
      "address": "200:1234::1",
      "notes": "home",
      "added": "2026-06-10T00:00:00+00:00",
      "online": true,
      "latency_ms": 1.5
    }
  ]
}
```

`online`/`latency_ms` come from an ICMPv6 ping over the mesh (`null` if unknown).

**POST** `/api/devices` · `{"name","address","notes?"}` — add (201). The address
must be a valid Yggdrasil address (`0200::/7`); names and addresses are unique.

**PUT** `/api/devices` · `{"address","name?","notes?"}` — rename / re-note.

**DELETE** `/api/devices` · `{"address"}` — remove.

**GET** `/api/devices/hosts` — `/etc/hosts`-style export for local name
resolution (MagicDNS-lite):

```json
{ "hosts": "200:1234::1\tlaptop laptop.ygg\n" }
```

---

### 10. Client-Side Exit Node

Route **this** node's traffic through another node that has its exit gateway
enabled (the consumer half of the exit-node feature).

**GET** `/api/client-exit`

```json
{ "enabled": true, "exit_address": "200:1234::1", "prefix": "::/0", "interface": "ygg0" }
```

**POST** `/api/client-exit`

```json
// start: route a prefix through a device
{ "enabled": true, "address": "200:1234::1", "prefix": "::/0" }
// stop
{ "enabled": false }
```

Adds/removes an IPv6 route for `prefix` via the exit node's Yggdrasil address on
the mesh interface. The Yggdrasil range stays on a more-specific route so mesh
connectivity and the path to the exit node are preserved. Full-tunnel (`::/0`)
is supported but experimental — prefer IPv4 underlay peering to avoid routing
loops. Requires host networking + `NET_ADMIN`.

---

### 11. Network Membership

A sovereign, self-hosted membership layer: the first device **creates** a
network and owns it; other devices **join** with the owner's approval. Trust is
anchored to a dedicated ed25519 **network key** (separate from the node key, so
it can be backed up or handed to a co-admin). The owner maintains a roster of
members, **signed by the network key**; members pin the network public key and
verify every roster they sync. No third party is involved, and the owner is only
needed when membership *changes* — never for traffic.

**Auth model:** operational management endpoints accept **either** a loopback
caller (the local trusted path) **or** a mesh caller (`0200::/7`) that presents a
valid admin **bearer token** bound to that mesh address — marked *(admin)* below
(see §12). Two endpoints are open over the mesh — the signed `roster` (read) and
`join-request` (queue), marked *(mesh)*. Two stay **loopback-only forever** —
key export/import — so the trust anchor can never be exfiltrated remotely.

- **GET** `/api/network` — status: `role` (`none`/`owner`/`member`), fingerprint,
  members, roster version, enforcement + firewall state, and (owner) pending requests.
- **POST** `/api/network/create` · `{"name"}` — become owner *(admin)*.
- **GET** `/api/network/invite` — owner's invite `{network_id, owner_address, fingerprint}` *(admin)*.
- **POST** `/api/network/join` · `{network_id, owner_address, name}` — pin + request to join *(admin)*.
- **POST** `/api/network/join-request` · `{name, ygg_address, node_key}` — owner queues a request *(mesh)*.
- **GET** `/api/network/roster` — signed roster for member sync *(mesh)*.
- **POST** `/api/network/approve|deny|revoke` · `{node_key}` — owner manages membership *(admin)*.
- **POST** `/api/network/sync` — member pulls + verifies the roster, reapplies firewall *(admin)*.
- **POST** `/api/network/enforcement` · `{enabled}` — toggle the membership firewall (immediate) *(admin)*.
- **POST** `/api/network/private-mode` · `{enabled}` — closed-enclave peering lock (applies on restart) *(admin)*.
- **GET** `/api/network/export-key` / **POST** `/api/network/import-key` — owner-key backup / co-admin *(loopback)*.
- **POST** `/api/network/leave` — leave and tear down enforcement *(admin)*.

**Enforcement** installs a default-deny chain on the Yggdrasil interface
allowing only member addresses (plus established/ICMPv6/Commander-port). When
enforcement is on, the exit-node gateway is also scoped to members. **Private
mode** additionally drops public peers and sets `AllowedPublicKeys` to member
keys. Secrets note: the network private key lives only on owner/admin devices
(chmod 600, gitignored) and is never logged.

### 12. Remote-Admin Devices

Pair a device (e.g. a phone) to drive the *(admin)* endpoints **over the mesh**.
A request is honored only under two independent factors, enforced together:

1. **Network identity** — it must originate from a Yggdrasil address (`0200::/7`)
   bound to an admin record. Yggdrasil addresses are self-certifying and, for a
   TCP connection, unspoofable, so this authenticates the calling device's key.
2. **Bearer proof** — `Authorization: Bearer rk_…`, a 256-bit token minted at
   pairing and bound to that mesh address. Stored only as a salted SHA-256.

A stolen token is useless without also controlling the enrolled node's Yggdrasil
key. Enrollment/revocation are **loopback-only** (you authorize a device by being
at the node once); tokens are per-node and never leave its config volume.

- **GET** `/api/admin/devices` — list paired devices (never returns tokens) *(loopback)*.
- **POST** `/api/admin/devices` · `{name, address?}` — authorize a device *(loopback)*.
  Returns the **token once**, plus a `pairing_qr` (data URI) and `base_url`. With
  `address` the token binds immediately; without it, **claim-on-first-use** within
  10 minutes (the first mesh address to use it is pinned).
- **DELETE** `/api/admin/devices/<id>` — revoke a device, immediately and locally *(loopback)*.

Tokens carry an optional expiry (default 90 days). Admin actions over the mesh
are appended to an audit log (`COMMANDER_AUDIT`). Transport note: over `ygg0`
Yggdrasil already provides E2E encryption + authenticated addressing, so the
bearer token is confidential in transit and management is never served to
non-mesh, non-loopback callers.

---

## Admin socket protocol

`yggadmin.Client.Send(request, arguments)` speaks Yggdrasil's native admin
protocol (NOT JSON-RPC):

- Request: `{"keepalive": false, "request": "getSelf", "arguments": {...}}`
- Reply: `{"request": {...}, "response": {...}, "status": "success"}`

It returns the `response` payload, or an error: a connectivity failure (socket
unreachable / empty reply) surfaces as HTTP **503**, and a protocol error
(`status != "success"` / unparseable reply) as HTTP **502**.

## Config management

The node config is generated as JSON on first boot (see
`yggdrasil/entrypoint.sh`) on a volume shared with the backend.
`yggconf.Read()` returns the parsed object or `nil` (it never fabricates a
config). `yggconf.PersistPeer()` reads the real config and writes it back
atomically (`0600`), preserving `PrivateKey` and all other settings. Peers take
effect immediately via the admin socket; the config edit is only for restart
durability — there is no SIGHUP reload.

---

## Environment Variables

- `PORT` — backend listen port (default `8080`)
- `YGGDRASIL_SOCKET` — admin socket path (default `/var/run/yggdrasil/yggdrasil.sock`)
- `YGGDRASIL_CONFIG` — config path (default `/etc/yggdrasil/yggdrasil.conf`)
- `YGGDRASIL_IFNAME` — interface name for exit-node NAT (default `ygg0`)
- `PEER_LISTEN_PORT` — inbound port advertised in invites (default `9001`)
- `PUBLIC_ADDRESS` — public IP/hostname for invites (optional; auto-detected if unset)
- `PUBLIC_PEERS_URL` — public peer list source
- `RATATOSKR_CORS_ORIGINS` — `*` (default) or a comma-separated allowlist of
  origins permitted to call `/api/*` from a browser
- `RATATOSKR_MAX_BODY_BYTES` — inbound request body cap in bytes (default
  `1048576`, 1 MiB)
- `RATATOSKR_RATE_LIMIT_RPS` — per-source-address sustained requests/second
  allowed on `/api/*` (default `20`; set to `0` to disable)
- `RATATOSKR_RATE_LIMIT_BURST` — per-source-address burst size (default `40`)

---

## Development

```bash
# Frontend build (static export consumed by the backend)
npm install && npm run build

# Backend (single static Go binary; serves the export if built)
go run ./cmd/ratatoskrd     # http://localhost:8080

# Tests + full gate (fmt, build, linux cross-build, vet, govulncheck, staticcheck)
go test ./...
./scripts/gate.sh
```

---

## Security Considerations

1. The admin socket grants full control of the node; the socket volume is
   mounted read-write because connecting to a Unix socket requires it.
2. The app container runs with host networking + `NET_ADMIN`/`NET_RAW` to manage
   exit-node forwarding/NAT. This is a meaningful privilege — run it only on
   hosts you control.
3. Running an exit node routes other nodes' traffic through your connection;
   understand the ISP/legal implications first.
4. Public peers added by bootstrap are operated by third parties.
5. `/api/peers` (add/remove) and `/api/bootstrap` are intentionally
   unauthenticated — peering is reversible and doesn't grant control-plane
   access — but every peer URI is still validated (scheme, length, no
   control characters) before it reaches the admin socket or gets persisted
   to `yggdrasil.conf`, and the API is body-size-capped and rate-limited by
   source address to bound abuse of an open endpoint.
6. When membership enforcement is on, the default-deny firewall still lets
   any mesh source reach the admin/Commander port (so a paired remote-admin
   device can always find the node) — access to it is gated entirely by the
   `requireAdmin` bearer-token check, not by roster membership.

---

**Version**: 0.3.0
