# Ratatoskr

**Sovereign Simplicity** — A clean, minimal GUI for managing your [Yggdrasil](https://yggdrasil-network.github.io) network node, with a sovereign membership layer.

Ratatoskr is designed to compete with Tailscale on ease of use while maintaining complete sovereignty—no central accounts, no third-party dependencies. The first device owns the network; others join with the owner's approval, enforced by a signed roster and an interface-level firewall.

> **Unofficial & independent.** Ratatoskr is a third-party project. It is **not affiliated with, endorsed by, or part of** the Yggdrasil Network project. It builds *on top of* Yggdrasil using its public admin API. "Yggdrasil" is used here only to describe the network it manages.

## Yes, it's a VPN — an unusually server-less one

By function, Ratatoskr manages a VPN: an encrypted overlay that makes your
devices reachable as if on one private network, regardless of where they
physically are. It belongs in the same category as Tailscale, ZeroTier, and
Nebula — all correctly called "mesh VPNs" despite not looking like classic
OpenVPN. What's genuinely different isn't *whether* it's a VPN, it's *how
little infrastructure it needs to be one*:

- **No coordination server — not even the reduced kind other mesh VPNs still
  need.** Tailscale and ZeroTier route data peer-to-peer, but both still
  depend on a control-plane server for peer discovery and key distribution —
  a company's infrastructure you trust and that could be compelled to hand
  over logs. Yggdrasil has no control plane at all, run by anyone. Peer with
  *any one* existing node (a friend, or a volunteer public peer) and get
  transitive reachability to everyone else through routing decisions made by
  nodes nobody centrally controls.
- **The address *is* the identity.** A regular IP is just a routing label
  anyone can claim — most VPNs bolt on a separate certificate system, or a
  coordination server assigning addresses to registered keys, to authenticate
  who's who. Yggdrasil addresses are cryptographically derived directly from
  a node's own public key, so they're self-certifying: you can't spoof
  someone else's address without their private key. Routing and identity are
  the same mechanism, not two systems stapled together.
- **No NAT-traversal tax.** No port forwarding, no dynamic DNS, no "which
  cloud region is my VPN server in" — the mesh routes around whatever
  topology your devices happen to be behind.
- **IPv6-only.** No IPv4 fallback exists (no NAT64/CLAT) — this is a design
  boundary, not a gap: it's part of what lets addresses be self-certifying and
  routing be coordinator-free in the first place.

What Ratatoskr adds on top — the owner-approved signed roster, the membership
firewall, remote-admin pairing — is an access-control layer for *your*
private group within that larger mesh. The **exit node** feature (routing
traffic through another node to exit with its IP) is the most VPN-shaped
piece of that, but every device on the mesh already has private, encrypted
reachability to every other device without it.

## Features

- 🎯 **Sovereign**: No external accounts or centralized services
- 🎨 **Clean Design**: Minimalist interface inspired by Apple system utilities
- 🐳 **Docker Native**: One-command deployment with Docker Compose
- 🔧 **Full Control**: Direct access to your Yggdrasil node via admin socket
- ⚡ **Zero-Config**: One-click bootstrap with public peers
- 📱 **QR Invites**: Generate QR codes for easy peer connections
- 🌐 **Exit Node**: Turn your node into a VPN gateway for others
- 📲 **Installable PWA**: Add to your phone's home screen; runs full-screen with a mobile bottom-tab UI and an offline app shell

## Stack

- **Frontend**: Next.js 14 (App Router), TypeScript, Tailwind CSS
- **Backend**: Go (standard-library `net/http`) — a single static binary that
  also serves the frontend's static export
- **Infrastructure**: Docker Compose; the backend ships as a ~20 MB distroless
  image (no Python, iptables, or iproute2 — it drives nftables, netlink, and
  ICMPv6 over the kernel directly)
- **Network**: Yggdrasil (official image wrapped with a Commander entrypoint)

## Quick Start

### Prerequisites

- Docker and Docker Compose installed
- A Linux host (the node and exit-node features use host networking)
- Port 8080 available on your host

### Launch

```bash
# Clone the repository
git clone https://github.com/<your-account>/ratatoskr.git
cd ratatoskr

# Start all services
docker-compose up --build
```

The interface will be available at `http://localhost:8080`

### Install on mobile (PWA)

Ratatoskr ships as an installable Progressive Web App. Open the node's UI in a
mobile browser and choose **Add to Home Screen** — it then launches full-screen
with a native-feeling bottom tab bar, app icon, and an offline app shell (the
service worker caches the shell and static assets but **never** caches `/api`
responses, so live mesh state is always fresh).

To reach a node from your phone, the phone must be able to talk to it — either
on the same LAN, or by running Yggdrasil on the phone and browsing to the node's
mesh address.

#### Remote management over the mesh

Management used to be loopback-only. You can now **pair a device** to administer
a node remotely: on the node's own UI, go to **Settings → Remote Admin Devices**,
authorize a device (optionally bound to its Yggdrasil address), and copy the
token / scan the pairing QR. The client then drives the node over the mesh with
an `Authorization: Bearer` token that's bound to its mesh address — so a leaked
token is useless without also controlling that device's Yggdrasil key. Enrollment
and revocation stay on the node itself, and the network key can never be exported
remotely. Details in [`backend/API.md`](backend/API.md) §12 and `ARCHITECTURE.md`.

### Architecture

```
┌──────────────────────────────────────────────────────────────┐
│  Docker Compose (host networking)                              │
│  ┌────────────────────────┐   ┌───────────────────────────┐  │
│  │  Yggdrasil Node        │   │  Ratatoskr                 │  │
│  │  (custom image)        │   │  (Go binary + Next export)│  │
│  │                        │   │                            │  │
│  │  admin socket ─────────┼──▶│  reads/writes socket (rw) │  │
│  │  config (JSON) ◀───────┼──▶│  persists peers to config │  │
│  │                        │   │  cap: NET_ADMIN (exit node)│  │
│  └────────────────────────┘   │  Port: 8080               │  │
│   shared volumes: config, socket                            │  │
└──────────────────────────────────────────────────┼───────────┘
                                                    │
                                          http://localhost:8080
```

Both containers run with `network_mode: host` and share two named volumes
(config + admin socket). The node's config is generated as JSON on first boot
with the admin socket pinned to the shared path, a deterministic interface name
(`ygg0`), and an inbound listener for peering invites. The backend talks to the
node over the admin socket and edits the shared config to persist peers.

## Design Philosophy

**Sovereign Simplicity** guides every design decision:

- **Monochrome Palette**: Clean slate grays (slate-50 to slate-900)
- **Single Accent**: Emerald-500 for active states and primary actions
- **Minimal UI**: No unnecessary elements or complex dashboards
- **Native Feel**: Inspired by Apple system utilities

## Project Structure

```
.
├── docker-compose.yml          # Orchestrates Yggdrasil + App
├── Dockerfile                  # Multi-stage build (Node + Go → distroless)
├── go.mod                      # Go module
├── cmd/ratatoskrd/             # Backend entrypoint (main.go)
├── internal/                   # Go backend packages
│   ├── server/                 # HTTP handlers + static serving
│   ├── yggadmin/               # Yggdrasil admin-socket client
│   ├── yggconf/                # Yggdrasil config read/write
│   ├── network/                # Membership: ed25519 signed roster
│   ├── firewall/               # Default-deny membership chain (nftables)
│   ├── exitnode/               # IPv6 exit gateway + client routing
│   ├── devices/                # Device book + ICMPv6 reachability
│   ├── admins/                 # Remote-admin device tokens
│   └── config/                 # Env-driven configuration
├── backend/
│   └── API.md                  # HTTP API contract
├── frontend/
│   ├── src/
│   │   ├── app/                # Next.js App Router pages
│   │   └── components/         # Reusable UI components
│   ├── package.json
│   ├── next.config.js          # Static export configuration
│   └── tailwind.config.ts      # Tailwind with sovereign palette
└── README.md
```

## Development

### Frontend Development

```bash
cd frontend
npm install
npm run dev
# Visit http://localhost:3000
```

### Backend Development

```bash
# Run the backend (serves the built frontend/out if present)
go run ./cmd/ratatoskrd
# API available at http://localhost:8080

# Build a static binary
CGO_ENABLED=0 go build -o ratatoskrd ./cmd/ratatoskrd

# Gate: format, build (incl. linux cross-build), vet, test, govulncheck, staticcheck
./scripts/gate.sh
```

### Production Build

```bash
# Build and run with Docker Compose
docker-compose up --build -d

# View logs
docker-compose logs -f

# Stop services
docker-compose down
```

## API Endpoints

> **Writing to the API from a script?** Every state-changing request (`POST`,
> `PUT`, `DELETE`) must send `Content-Type: application/json` or it is rejected
> with 415. That requirement is what stops a web page you happen to visit from
> driving this node over loopback — see
> [Request requirements](backend/API.md#request-requirements). Most endpoints
> also require local or mesh-admin access.

- `GET /api/status` - Backend and Yggdrasil socket health check
- `GET /api/self` - Get node information (address, key, subnet, routing entries)
- `GET /api/peers` - List connected peers
- `POST /api/peers` - Add a peer at runtime (body: `{"uri": "..."}`) and persist it
- `DELETE /api/peers` - Remove a peer (body: `{"uri": "..."}`)
- `GET /api/invite` - Generate a peering invite (QR + URI) from the node's public address
- `POST /api/bootstrap` - Auto-connect to public peers (magic button)
- `GET /api/exit-node` - Current exit-node (IPv6 gateway) status
- `POST /api/exit-node` - Enable/disable IPv6 gateway mode (body: `{"enabled": bool}`)
- `GET|POST|PUT|DELETE /api/devices` - Device book ("My Devices") CRUD
- `GET /api/devices/hosts` - `/etc/hosts` export for local name resolution
- `GET /api/client-exit` - Whether this node routes through a remote exit node
- `POST /api/client-exit` - Route through a device (body: `{"enabled","address","prefix"}`)
- `GET /api/network` - Membership status (owner/member/none) + enforcement state
- `POST /api/network/create` - Create a network and own it (loopback only)
- `POST /api/network/join` - Request to join via an invite (loopback only)
- `POST /api/network/approve|deny|revoke` - Owner manages membership (loopback only)
- `GET /api/network/roster` - Signed roster (mesh-reachable, for member sync)
- `POST /api/network/sync` - Member pulls + verifies the roster (loopback only)
- `POST /api/network/enforcement` - Toggle the membership firewall
- `POST /api/network/private-mode` - Toggle closed-enclave peering lock

**Full API docs**: [`backend/API.md`](backend/API.md)

## Roadmap

- [x] Basic UI scaffold with navigation
- [x] Backend API with socket detection
- [x] Full stack integration
- [x] Yggdrasil admin socket communication
- [x] Zero-config bootstrap with public peers
- [x] Exit node (VPN gateway) support
- [x] QR code invite generation (public underlay address)
- [x] Peer management interface (UI)
- [x] Real-time node statistics
- [x] First-run wizard with confetti
- [x] Settings page with exit node toggle
- [x] Manual peer add/remove endpoints (live via admin socket + persisted)
- [x] Exit node via IPv6 forwarding + NAT (modern, post-TunnelRouting)
- [x] Device book ("My Devices") — named inventory with live reachability
- [x] Client-side exit node (route this node through a chosen device)
- [x] Local name resolution (MagicDNS-lite /etc/hosts export)
- [x] Network ownership — first device owns the network, others join with approval
- [x] Signed roster + owner-approved join, with owner-key backup/co-admin
- [x] Membership enforcement (default-deny firewall scoped to members)
- [x] Private-network mode (closed enclave: drop public peers, member-locked peering)
- [x] Installable PWA (manifest + service worker, mobile bottom-tab nav, offline shell)
- [x] Remote-admin auth (address-bound bearer tokens; pair a phone to manage a node over the mesh)
- [ ] Remote-control client UX (full mobile flow on top of the remote-admin API)
- [ ] Network topology visualization
- [ ] WebSocket real-time updates
- [ ] IPv4 (NAT64) exit support
- [ ] FIPS-validated crypto / accreditation (regulated deployments)

## Contributing

This project is in active development. Contributions welcome!

## License

Licensed under the [Apache License 2.0](LICENSE). See [`NOTICE`](NOTICE) for
attributions, including the Yggdrasil (LGPL-3.0) dependency that Ratatoskr
orchestrates as a separate process.

---

**Vibed with [Shakespeare](https://shakespeare.diy)**
