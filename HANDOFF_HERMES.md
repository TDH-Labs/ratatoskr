# Ratatoskr Go Backend Port — Handoff

**Date:** 2026-06-28 · **From:** Claude Code session · **To:** Hermes

The Python/Flask → Go backend port is **functionally complete** (all 11 phases,
gated + pushed). This doc covers the **follow-up tasks** the user asked to run
and the **two compose bugs** found during end-to-end validation. Pick up from
"Remaining work" below.

---

## Where everything is

- **Repo:** `TDH-Labs/ratatoskr` (private). You are `adamrmatar` (org admin).
- **Branch:** `claude/go-backend-port` — has the whole port. **`main` is
  untouched** (still `5487f10`). Nothing merged yet.
- **Local clone:** `~/workspace/ratatoskr` (currently checked out on the branch).
- **Module path:** `github.com/tdhlabs/ratatoskr` (lowercase — internal only,
  never go-getted; don't "fix" the casing, it'd touch every import).
- **Go toolchain:** pinned `go1.26.4` in `go.mod`.
- **Tracker:** `PORT_PROGRESS.md` (all 11 boxes checked + Completion section).

### Key commits on the branch
- `efd5b63` Phase 10 (retire Python) — last port commit
- `f799b51` live Linux integration tests
- `9c94e2d` CI (GitHub Actions)
- **Uncommitted/just-committed:** the two compose fixes (see below) — verify
  they're committed with `git -C ~/workspace/ratatoskr log --oneline -3`.

---

## How to verify / run

```bash
cd ~/workspace/ratatoskr

# Standing gate (must stay green): fmt, build, GOOS=linux build, vet, test,
# govulncheck, staticcheck.
./scripts/gate.sh

# Live Linux integration tests (nftables/netlink/ICMPv6) — need a real kernel.
docker run --rm --privileged -v "$PWD":/src -w /src golang:1.26 \
  go test -tags integration -run Live -v ./internal/firewall/ ./internal/exitnode/ ./internal/devices/

# Full stack (real Yggdrasil node + Go app). Host networking, so curl via a
# host-net sidecar (the app image is distroless — no shell/curl inside):
docker compose up -d --build
docker run --rm --network host curlimages/curl:latest -s http://localhost:8080/api/self
docker compose down -v   # -v wipes the config volume so the entrypoint regens
```

Optional security scan (out-of-band, needs Docker + the local VibeHard checkout
at `~/dev/drydock`): the scratchpad runner `vh-gate.ts` runs semgrep/gitleaks/
trivy scoped to `go.mod`+`cmd`+`internal`.

---

## Remaining work

### 1. CI — ✅ DONE (`9c94e2d`)
`.github/workflows/ci.yml` runs three jobs on push/PR: **gate**, **integration**
(live Linux tests as root), **docker** (build image + boot + smoke-curl). Token
has `workflow` scope, so the push registered it. **Verify the first run is green:**
`gh run list --repo TDH-Labs/ratatoskr --branch claude/go-backend-port`. If the
`integration` job fails because the runner lacks the nft kernel module, drop that
job to `continue-on-error` rather than weakening the gate.

### 2. Merge `claude/go-backend-port` → `main` — ⏳ NOT DONE (user-authorized)
The user explicitly authorized the merge. **Do it once CI is green** (and ideally
after task #3 confirms live e2e):
```bash
cd ~/workspace/ratatoskr
git fetch origin && git checkout main && git pull --ff-only
git merge --no-ff claude/go-backend-port -m "Merge: Go backend port (phases 0-10)"
git push origin main
```
The branch descends from `main`, so this is clean. `--no-ff` keeps the port as a
visible merge. After merging, the Go binary is the default backend.

### 3. End-to-end against a real Yggdrasil node — ⚠️ IN PROGRESS, NEEDS FINISH
This surfaced **two real pre-existing bugs** (the compose stack never worked).
Both are **fixed in `yggdrasil/`** (commit them if not already):

1. **Dead base image** — `yggdrasil/Dockerfile` referenced
   `yggdrasilnetwork/yggdrasil:latest` (does not resolve). Fixed →
   `ghcr.io/yggdrasil-network/yggdrasil-go:latest` (the official image; has
   `/usr/bin/yggdrasil` + `yggdrasilctl`, sh/sed present).
2. **Admin socket landed outside the shared volume** — modern
   `yggdrasil -genconf` omits `AdminListen`, so the entrypoint's `sed`-replace
   no-op'd and Yggdrasil used its default `/var/run/yggdrasil.sock` instead of
   the shared `/var/run/yggdrasil/yggdrasil.sock`. Fixed in
   `yggdrasil/entrypoint.sh` — it now strips any `AdminListen` line and injects
   ours as the first key.

**What's confirmed:** the Yggdrasil node boots with a real mesh address (saw
`Interface IPv6: 205:11e4:...:cb60/7` on `ygg0`). **What's NOT yet confirmed:**
that the Go app reads it live — the rebuild after the entrypoint fix kept getting
killed (long `docker compose up --build`; the app image rebuild is the slow part).

**To finish:** `docker compose down -v && docker compose up -d --build`, wait for
`socket_responsive:true`, then confirm `/api/self` returns a `0200::/7` address
(not a `dial ... no such file` error). The fix is logically correct; it just
needs one clean rebuild + curl to prove. Then add a one-line note to
PORT_PROGRESS "Completion".

### 4. Next.js 14 → 15 upgrade — ❌ NOT STARTED
Tracked as **[issue #1](https://github.com/TDH-Labs/ratatoskr/issues/1)**:
`next@14.2.35` has 5 HIGH CVEs (middleware bypass, SSRF, 3× DoS) + `postcss`.
This is **frontend work, independent of the backend port** — do it on its own
branch off `main` (after the merge), not on `claude/go-backend-port`.
- Bump `next` → ≥15.5.16 (or 16.x) and `postcss` → ≥8.5.10 in
  `frontend/package.json`; `npm install`.
- Handle 14→15 breaking changes: async request APIs (`cookies()`/`headers()`/
  `params`), caching defaults. The app uses `output: 'export'` (static), App
  Router, `trailingSlash: true` (`frontend/next.config.js`).
- Verify `npm run build` produces `frontend/out` with `sw.js` +
  `manifest.webmanifest` (the Go backend serves these; the PWA must keep working).
- Re-run trivy/depvuln → expect 0 HIGH. Close issue #1.

---

## Other follow-ups (lower priority)
- **Live mesh peering/membership e2e:** the container e2e proves app↔node socket;
  a true two-node test (join/approve/roster sync over real mesh) needs two hosts.
- **Stale holding branch:** `ratatoskr/go-backend-port` on
  `adamrmatar/yggdrasil-network.github.io` is fully superseded — safe to delete.
- **`backend_version`:** Go reports `0.5.0`; the retired Python reported `0.4.0`.
  Intentional bump (new backend); frontend only displays it.

## Guardrails (hold these)
- Don't break `main` until the merge; keep the branch's gate green.
- The Go port drives nftables/netlink/ICMPv6 directly (no iptables/ip/ping
  subprocesses) — keep it that way; Linux-only code stays behind
  `//go:build linux` with a non-Linux stub + `GOOS=linux` compile verification.
- HTTP contract stays byte-compatible with `backend/API.md` (`contract_test.go`
  enforces it). ed25519 roster canonical JSON must stay byte-identical to the
  original Python (`internal/network/canonical.go`).
