# Ratatoskr — Handoff & Status

Independent, unofficial GUI + backend for managing a **private Yggdrasil mesh**
with a Tailscale-like UX and **no coordination server**. Start with `README.md`
and `ARCHITECTURE.md` for the full picture; this file is the working status and
next steps.

> Not affiliated with or endorsed by the Yggdrasil Network project. Ratatoskr
> runs Yggdrasil as a separate process and talks to it over its admin API.

## Current status: build/test-verified, NOT live-mesh-tested

- Frontend builds (Next.js static export). Backend: **51 unit tests pass**.
- **Has NOT been run on a real two-node Yggdrasil network.** Membership
  sync/signing, firewall enforcement, exit-node, client-exit routing, and device
  reachability are verified only at the logic/unit level. Treat the live path as
  unverified until the checklist below passes.

## Run it (Linux host required)

```bash
docker-compose up --build      # UI at http://localhost:8080
```

Needs a real Linux host: host networking, the Yggdrasil `tun` device,
`ip6tables`, `NET_ADMIN`. Docker Desktop on macOS/Windows will not behave
correctly.

## Live two-node verification checklist

1. Node A up → **Create network** (becomes owner). Node B up.
2. On B: **Join** with A's invite → on A: **Approve** → on B: **Sync**.
3. Get them peered (Connect to Public Mesh, or add each other as peers); confirm
   `getPeers` and the dashboard show the link.
4. On A: enable **Enforcement** → confirm a non-member is dropped and B (member)
   still reaches A (ping over the mesh).
5. On A: enable **Exit node** (auto-scoped to members) → on B: **Use as exit** →
   verify B's egress goes through A.
6. **Device book**: add B on A → confirm online + latency; test **Copy hosts**.
7. **Private mode**: enable → restart the node → confirm public peers dropped and
   only member keys may peer.

## Security notes

- Management endpoints are **loopback-only**; only the signed `roster` and the
  `join-request` queue are reachable over the mesh.
- The **network private key** is the trust anchor: `chmod 600`, gitignored,
  never commit or log it. Back it up (`export-key`) and consider promoting a
  second device as co-admin (`import-key`).
- The app runs with host networking + `NET_ADMIN`/`NET_RAW` (it edits host
  firewall/routing). Run only on hosts you control.
- **No database** — all state is small JSON files on the config volume.

## Known limitations / deliberate non-goals

- Linux only; IPv6-only exit (no NAT64/IPv4 egress).
- No app-layer auth beyond loopback (remote management would need real auth).
- Not FIPS-validated / not accredited.
- No central coordinator *by design*: no automatic discovery, no instant
  fleet-wide revocation, no SSO/team identity. Revocation is eventually
  consistent (members drop a revoked device on next roster sync).

## Roadmap

- **Mobile — PWA (DONE):** the web UI is now an installable PWA (manifest +
  service worker, mobile bottom-tab nav, offline app shell; `/api` is never
  cached so live state stays fresh). Build/lint-verified here; **installation +
  offline behavior on a real phone is still unverified**, like the rest of the
  live path.
- **Mobile — remote-admin auth (DONE):** management is no longer loopback-only.
  A device can be paired (Settings → Remote Admin Devices) to drive operational
  endpoints over the mesh under two factors enforced together — an unspoofable
  Yggdrasil source address **and** an address-bound bearer token (`admins.py`,
  `require_admin`). Enrollment/revocation are loopback-only; key export/import
  stay loopback-only forever. Build/test-verified (68 backend tests); **not yet
  exercised on a live two-node mesh**.
- **Mobile — remote-control client UX (NEXT):** the API client already supports a
  remote base URL + token (`setRemoteConfig` in `lib/api.ts`); what's left is the
  on-phone flow (scan pairing QR → store config → manage). A native node +
  management app is a much larger effort (OS VPN APIs).
- **Fleet-wide admin (LATER):** today admin tokens are per-node. A network-key
  -signed capability (verified against the pinned network public key every node
  already holds) would allow one credential across all nodes; trade-off is
  harder network-wide revocation (needs a roster-distributed revocation list).
- Semi-automatic device discovery from `getPeers`/`getSessions` (one-click
  trust + name).
- Persist enforcement across restarts (reconcile firewall on startup).
- Network topology view; WebSocket live updates.
- Regulated track (long-term): FIPS-validated crypto, audit logging, RMF/ATO.

## Provenance

Extracted from `adamrmatar/yggdrasil-network.github.io` (branch
`claude/yggdrasil-tailscale-diagnosis-tpu78l`, the original Commander work),
rebranded to Ratatoskr with fresh git history. Apache-2.0; see `NOTICE`.
