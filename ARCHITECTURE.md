# Ratatoskr — Architecture

> Ratatoskr is an independent, unofficial project. It is **not** affiliated with
> or endorsed by the Yggdrasil Network project; it builds *on top of* Yggdrasil
> using its public admin API.

This document describes how Ratatoskr is put together and the design decisions
behind it. It reflects the current implementation.

---

## 1. Philosophy

Ratatoskr aims to give the everyday ease of Tailscale **without a coordination
server** — no central account, no third-party control plane, no cloud
dependency. It leans on properties Yggdrasil already provides:

- **Self-certifying identity** — a node's IPv6 address is derived from its
  public key, so identity cannot be forged and needs no central key authority.
- **End-to-end encrypted IPv6 routing** — Yggdrasil handles the data plane.

On top of that, Ratatoskr adds a thin, **self-hosted** membership layer: the
first device *owns* a network and others *join* with the owner's approval. The
owner is only needed when membership **changes** — never for traffic — which
makes the design tolerant of disconnected/intermittent operation.

Non-goals: a hosted control plane, SSO/team identity, fleet-wide instant
revocation, or (currently) accredited/FIPS-validated crypto.

---

## 2. Components & topology

Two containers, orchestrated by Docker Compose, sharing two named volumes and
the host network namespace (Linux only):

```
┌────────────────────────────────────────────────────────────────┐
│  Docker Compose (network_mode: host)                             │
│                                                                  │
│  ┌──────────────────────────┐      ┌─────────────────────────┐  │
│  │  yggdrasil  (node)        │      │  app  (Ratatoskr)       │  │
│  │  custom image + entrypoint│      │  Go binary + static Next.js│ │
│  │                           │      │  cap: NET_ADMIN, NET_RAW│  │
│  │  admin socket  ───────────┼─────▶│  reads/writes socket    │  │
│  │  config (JSON) ◀──────────┼─────▶│  persists peers/membership│ │
│  │  tun: ygg0                │      │  manages nftables/routes │ │
│  └──────────────────────────┘      └────────────┬────────────┘  │
│   volumes: yggdrasil-config, yggdrasil-socket    │ :8080         │
└──────────────────────────────────────────────────┼─────────────┘
                                                    │
                                          http://localhost:8080
```

- **`yggdrasil` container** (`yggdrasil/Dockerfile` + `entrypoint.sh`): wraps the
  official Yggdrasil image. On first boot it generates a JSON config and pins
  three things: the admin socket to the shared path, a deterministic interface
  name (`ygg0`), and an inbound `Listen` (so peering invites work). An existing
  config is never modified, so node identity persists.
- **`app` container** (`Dockerfile`): multi-stage build — Node builds the static
  Next.js export, Go builds a single static binary that serves that export and
  the API. The final image is `distroless/static` (~20 MB; no Python, iptables,
  or iproute2). Runs with host networking + `NET_ADMIN`/`NET_RAW` so it can
  manage the exit-node gateway, client routing, and the membership firewall on
  the host via nftables/netlink, and reach the `ygg0` interface.

Both containers run with host networking; the `app` is reachable on
`:8080`.

---

## 3. Backend modules

| Module | Responsibility |
|--------|----------------|
| `cmd/ratatoskrd` + `internal/server` | HTTP server: REST API + static file serving; route guards (`requireAdmin`/`localOnly`); node identity, private-mode config edits. |
| `internal/yggadmin` | Yggdrasil admin-socket client (native framing). |
| `internal/yggconf` | Atomic read/write of `yggdrasil.conf`, preserving `PrivateKey`. |
| `internal/exitnode` | IPv6 exit **gateway** (forwarding + NAT) and **client-side** exit consumption (route a prefix through a chosen node). |
| `internal/devices` | Device book ("My Devices"): named address book, ICMPv6 reachability, hosts export. |
| `internal/network` | Membership: network key, ed25519 signed roster (canonical JSON), join/approve/revoke, owner key backup/import. |
| `internal/firewall` | Membership enforcement: default-deny `ygg0` chain scoped to member addresses (nftables/netlink). |
| `internal/admins` | Remote-admin device tokens: mint/verify/revoke address-bound bearer tokens, audit log. |

### Admin socket protocol

Ratatoskr speaks Yggdrasil's native admin protocol (not JSON-RPC):

```
request : {"keepalive": false, "request": "getSelf", "arguments": {...}}
reply   : {"request": {...}, "response": {...}, "status": "success"}
```

`yggadmin.Client.Send()` returns the `response` payload or an error on a
non-`success` status / unreachable socket (a connectivity failure maps to HTTP
503, a protocol error to 502). Used for `getSelf`, `getPeers`, `addPeer`,
`removePeer`.

---

## 4. State model — no database

All state is small JSON files on the shared config volume. There is no SQL/NoSQL
store, cache, or message broker.

| File | Contents |
|------|----------|
| `/etc/yggdrasil/yggdrasil.conf` | The node's own config (JSON). Ratatoskr reads it and writes back atomically, preserving `PrivateKey` and other fields. |
| `commander-devices.json` | Device book entries (name → Yggdrasil address). |
| `commander-network.json` | Membership state: role, network key (owner only), signed roster, pending requests, enforcement/private flags. |
| `commander-state.json` | Exit-node + client-exit runtime state. |
| `commander-admins.json` | Remote-admin devices: per-token salted hash, bound mesh address, expiry. `chmod 600`. |
| `commander-audit.log` | Append-only JSON lines of admin actions (who/source/when). |

> The on-disk identifiers retain the project's internal `commander-*` prefix;
> they are implementation details independent of the product name.

Peers added at runtime take effect **immediately** via the admin socket and are
**persisted** to the config for restart durability — there is no SIGHUP reload
across containers.

---

## 5. Membership model

The headline feature: a sovereign "network with an owner".

```
   Owner device                         Joining device
   ───────────                          ──────────────
   create_network()                     join(invite)  ── pins network pubkey
     │ generates ed25519 NETWORK KEY        │
     │ roster v1 (signed)                   │  POST /network/join-request ──▶ owner queues
     │                                       
   approve(node_key) ── roster v+1 (re-signed)
     │
   GET /network/roster (signed) ◀── member sync ── verify against pinned key
                                         │
                                   apply firewall (allow members)
```

- **Trust anchor:** a dedicated ed25519 **network key**, separate from the
  Yggdrasil node key, so it can be backed up or handed to a co-admin
  (export/import). Ownership = possession of this key.
- **Roster:** the member list, signed with the network key (PyNaCl). Members pin
  the network public key at join and verify every roster they sync; tampered or
  wrong-key rosters are rejected, and older versions can't be replayed.
- **Join:** owner-approved. A joiner pins the network and POSTs a request to the
  owner over the mesh; the owner approves, the roster re-signs, members re-sync.
- **Resilience:** the network key can be exported and imported by a second
  device (co-owner), so losing the first device doesn't orphan the network.

### Authentication: local-or-mesh-admin

The local trusted path needs no token: a **loopback** caller administers the node
*from* that node. Beyond loopback, operational endpoints (`create`, `approve`,
`revoke`, `enforcement`, `private-mode`, `sync`, `leave`, …) also accept a
**remote admin** over the mesh, gated by two independent factors enforced
together (`admins.py`, `require_admin`):

1. **Network identity** — the request must originate from a Yggdrasil address
   (`0200::/7`) bound to an admin record. Yggdrasil addresses are self-certifying
   and, for TCP, unspoofable, so this authenticates the caller's node key for
   free; it also guarantees the request actually arrived over the encrypted mesh,
   never cleartext LAN.
2. **Bearer proof** — a 256-bit token (`Authorization: Bearer rk_…`), minted at
   pairing and bound to that mesh address, stored only as a salted SHA-256.

A stolen token is inert without also controlling the enrolled node's Yggdrasil
key; a compromised *member* node without the token cannot administer. Enrollment
and revocation are **loopback-only** (you authorize a device by being at the node
once), tokens are per-node, and revocation is immediate and local. Two endpoints
stay open over the mesh as before — the signed `roster` (read) and `join-request`
(queue); and **key export/import stay loopback-only forever**, so the trust
anchor can never be exfiltrated remotely and remote admins can operate the
network but never mint new admins. See `backend/API.md` §12.

---

## 6. Enforcement & private mode

Membership only matters if it restricts access. Yggdrasil is a *public* global
mesh, so two complementary mechanisms make a network private:

- **Enforcement firewall** (`internal/firewall`, immediate, restart-independent):
  a default-deny chain on `ygg0` that accepts only member addresses, plus
  established/return traffic, ICMPv6, and the **join-request port** — not the
  management port. Rebuilt on every roster change; the owner's own address is
  always included to prevent self-lockout.

  The port split is what makes this enforcement rather than theatre. The chain
  previously carried a bare `tcp dport 8080` accept with no source match, so
  every mesh node — including a revoked one — still reached the whole control
  plane with enforcement on. It couldn't just be narrowed to members, because an
  unjoined device is not a member and still has to call `join-request`, and
  nftables can't match an HTTP path. Serving that one endpoint on its own
  listener (`JOIN_PORT`, default 8081) lets the firewall open exactly it; the
  management port gets no rule at all, and members reach it through their own
  source-address accept.
- **Private mode** (config-level, applies on node restart): drops public peers
  and sets `AllowedPublicKeys` to member node keys, turning the substrate into a
  closed enclave.

When enforcement is active, the exit-node gateway is also **scoped to members**,
so the public mesh can't use the node as a free exit via the FORWARD path.

---

## 7. Exit node (IPv6 gateway)

`TunnelRouting` was removed from Yggdrasil in v0.4, so exiting is done at the
host networking layer:

- **Server / gateway:** enable IPv6 forwarding and masquerade (NAT) traffic
  arriving over `ygg0` and leaving via another interface. Idempotent, tagged for
  clean removal, scoped to members when enforcement is on. IPv6 only.
- **Client / consumer:** route a chosen prefix (default `::/0`) through a member
  node's Yggdrasil address. The mesh range stays on a more-specific route so
  mesh connectivity and the path to the exit node are preserved. Full-tunnel is
  supported but experimental.

---

## 8. Device book & name resolution

A node-local, owner-curated address book (the sovereign analogue of Tailscale's
device list / MagicDNS). Addresses are validated against `0200::/7`; online
status is measured by parallel ICMPv6 pings over the mesh. `GET
/api/devices/hosts` exports `/etc/hosts`-style `name → address` lines for local
name resolution.

---

## 9. Security model & trust

- **Identity** is cryptographic and self-certifying (address = key hash); no key
  authority can impersonate a node.
- **The owner/network key** is sensitive: stored only on owner/admin devices,
  `chmod 600`, gitignored, never logged. Compromise lets an attacker admit rogue
  devices — treat it like a CA key.
- **Revocation** is eventually-consistent: a revoked member is cut off from each
  node as that node re-syncs the roster and rebuilds its firewall.
- **The app runs privileged** (host net + `NET_ADMIN`/`NET_RAW`) to manage host
  networking — run it only on hosts you control.

---

## 10. Directory layout

```
.
├── docker-compose.yml          # Orchestrates the node + app (host networking)
├── Dockerfile                  # Multi-stage: Next.js build + Go build → distroless
├── start.sh                    # Convenience launcher
├── scripts/gate.sh             # CI gate: fmt, build, vet, test, govulncheck, staticcheck
├── go.mod
├── yggdrasil/
│   ├── Dockerfile              # Wraps the official Yggdrasil image
│   └── entrypoint.sh           # Generates/pins config on first boot
├── cmd/ratatoskrd/             # Backend entrypoint (main.go)
├── internal/
│   ├── server/                 # HTTP API + static serving + route guards
│   ├── yggadmin/               # Yggdrasil admin-socket client
│   ├── yggconf/                # yggdrasil.conf read/write
│   ├── network/                # Membership: keys, ed25519 signed roster
│   ├── admins/                 # Remote-admin device tokens (mesh management)
│   ├── firewall/               # Membership enforcement (ygg0 default-deny, nftables)
│   ├── exitnode/               # Exit gateway + client-side exit routing
│   ├── devices/                # Device book + reachability + hosts export
│   └── config/                 # Env-driven configuration
├── backend/
│   └── API.md                  # Full API reference (HTTP contract)
└── frontend/
    └── src/
        ├── app/                # Pages: dashboard, peers, devices, network, settings
        ├── components/         # Sidebar, wizard, modals, cards
        └── lib/api.ts          # Typed API client
```

---

## 11. Known limitations

- **Linux host required** (host networking, `tun`, `ip6tables`).
- **IPv6-only** exit (no NAT64/IPv4 egress).
- **Remote management** is gated by address-bound bearer tokens over the mesh
  (`admins.py`); this is per-node (no fleet-wide admin yet) and relies on
  Yggdrasil for transport security rather than terminating TLS itself.
- **Not accredited / not FIPS-validated** — unsuitable as-is for regulated
  (e.g. defense) deployments without significant additional work.
- Live multi-node behavior (cross-node sync, firewall/peering effects) should be
  validated on real nodes; unit tests cover the logic, not the live mesh.
