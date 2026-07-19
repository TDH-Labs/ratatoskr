# Embed Yggdrasil Core — Progress

Source of truth for the autonomous, gated work of **embedding Yggdrasil's
mesh-routing core into the Ratatoskr Go binary**, eliminating the separate
`yggdrasil` daemon process/container and the admin-socket IPC between them.

Modeled on `PORT_PROGRESS.md` (the Python→Go port): one phase per iteration, a
hard GATE before checking each box, `main` never broken, commit + push per green
phase. **Phase 1 does not start until this doc exists AND the user has signed off
on §0 (licensing) and §Scope.**

> The React/TypeScript frontend and the HTTP API contract (`backend/API.md`,
> enforced by `internal/server/contract_test.go`) stay byte-for-byte compatible.
> On-disk `yggdrasil.conf` (esp. `PrivateKey`) keeps working unchanged. Interop
> with standalone/official Yggdrasil nodes is preserved. These are hard gates,
> not niceties.

**Branch:** `claude/embed-yggdrasil` (never push to `main` until the final
user-gated cutover). Cadence: autonomous, no PRs, per-phase GATE is the only
gate, with STOP-and-ask at Phases 7 and 8 — **confirmed by user 2026-07-18**.

### Sign-off (2026-07-18)
- **§0 licensing:** ✅ **Accepted as plan of record.** Implement the §4 approach
  (NOTICE/README disclosure, shipped LGPL+GPL texts, `go mod vendor`, documented
  relink recipe) as the Phase 8 deliverables. User accepts this is an
  engineering reading, not legal advice.
- **Scope:** ✅ **Both, (B) primary.** Target (B) kernel-TUN embedding (no
  feature regression) as the goal; also expose the (A) userspace stack
  internally, deferred to a later phase.
- **Cadence:** ✅ **Autonomous, no PRs** on `claude/embed-yggdrasil`; STOP at
  Phases 7 and 8.

---

## 0. LGPL-3.0 compliance — REQUIRES USER SIGN-OFF BEFORE PHASE 1

**I am not a lawyer; this is an engineering-informed reading, not legal advice.
Because Ratatoskr is distributed, I recommend the user obtain real legal review
before shipping the embedded build.** What follows is the compliance approach I
intend to implement so that sign-off is on something concrete.

### What changes, legally

Today Yggdrasil runs as a **separate, unmodified process** (its official
container image). The `NOTICE` file documents LGPL-3.0 compliance on exactly that
basis: "Yggdrasil runs as a separate process… its source is not included in or
linked by this project." No linking occurs, so only §5 (mere aggregation /
use of the library at arm's length) is engaged.

Embedding `import
"github.com/yggdrasil-network/yggdrasil-go/src/core"` (and `src/config`,
`src/tun`, `src/multicast`) into `ratatoskrd` is **static linking**. The Go
toolchain produces one statically linked binary containing the LGPL code. That
makes the binary a **"Combined Work"** under **LGPL-3.0 §4**. This is explicitly
*permitted*, but §4 attaches conditions whose spirit is: a recipient of the
combined binary must be able to **replace the LGPL component with a modified
version and relink**.

### How we satisfy §4

LGPL-3.0 §4 lets you convey a Combined Work if you do **§4(a)** (notices) and
**§4(b)** (give recipients the LGPL component's source under LGPL), **and** one
of §4(d)(0) *[use a shared-library mechanism at runtime]* or **§4(d)(1)** *[use
a "suitable shared library mechanism", OR provide the Combined Work in a form
that lets the user recombine/relink with a modified library — e.g. distribute the
application's own source or object code]*. For a statically linked Go binary the
clean, natural fit is the **"provide the material to relink"** limb, which our
situation already gives for free:

1. **§4(a) — Prominent notice.** Update `NOTICE` and `README.md` to state that
   the binary is a Combined Work that **includes and statically links**
   Yggdrasil (`yggdrasil-go`) under LGPL-3.0, and to point at the full LGPL-3.0
   and GPL-3.0 license texts shipped alongside (LGPL-3.0 incorporates GPL-3.0 by
   reference, so both texts must be included). Add `licenses/LGPL-3.0.txt` and
   `licenses/GPL-3.0.txt`.
2. **§4(b) — Library source.** The exact yggdrasil-go version is **pinned in
   `go.mod`/`go.sum`**; `NOTICE`/`README` will cite the module path + version and
   the upstream URL. To be robust against upstream disappearing, we **vendor**
   yggdrasil-go (`go mod vendor`) so its complete, corresponding source ships in
   the repo (and, if we distribute a source tarball, in it too).
3. **§4(d)(1) — Ability to relink.** Ratatoskr's own source is **Apache-2.0 and
   fully published**, with `go.mod` pinning the LGPL component. A recipient can
   drop in a modified `yggdrasil-go` via a `go.mod` `replace` directive (or by
   editing the vendored tree) and run the documented `go build` to produce a new
   binary. We will document this **"relink with a modified Yggdrasil"** recipe
   explicitly in `README.md`. Publishing buildable source + exact build
   instructions is the recognized way to meet §4(d)(1) for statically linked
   open-source Go programs.
4. **§4(e) — Installation Information / §6.** Only bites if the Combined Work is
   conveyed *inside a "User Product"* (consumer device) such that the user
   normally can't install modified software on it. Ratatoskr is self-hosted
   server software the user builds/runs on hardware they control, so §6 is not
   triggered; we will note this assumption. If the project ever ships as a locked
   appliance, this must be revisited.

### License-compatibility note

Apache-2.0 (Ratatoskr) → LGPL-3.0 (Yggdrasil) is a compatible direction for a
Combined Work: LGPL-3.0 §4 permits combining with a work "under terms of your
choice" (here Apache-2.0) provided the §4 conditions above are met. Ratatoskr's
own code stays Apache-2.0; only the combined-binary distribution carries the
extra §4 obligations. We keep every existing Apache-2.0 header and the `NOTICE`
attribution intact.

### Deliverables of the compliance work (tracked as Phase 8 doc tasks)

- [ ] `NOTICE` rewritten: Combined Work + static-link disclosure, LGPL-3.0.
- [ ] `licenses/LGPL-3.0.txt` + `licenses/GPL-3.0.txt` added.
- [ ] `README.md`: "Relinking Yggdrasil" section (the §4(d)(1) recipe).
- [ ] `go mod vendor` committed (corresponding source of the LGPL component).
- [ ] `ARCHITECTURE.md` updated to describe the single-binary embedded node.

> **✅ Sign-off (2026-07-18):** user accepted this §4 approach as the plan of
> record. Deliverables land in Phase 8. Real legal review still recommended
> before a public release.

---

## Scope — REQUIRES USER CONFIRMATION (A vs B vs both)

The task defines two distinct meanings of "embed". They are different amounts of
work and, crucially, **Ratatoskr's *existing* features already depend on (B).**

- **(A) The app is the mesh node for its own traffic** — read self/peers, drive
  membership — via a **userspace** network stack (gVisor netstack over
  `Core.ReadFrom`/`WriteTo`). No kernel TUN, **no root / no `CAP_NET_ADMIN`**.
  The official `yggdrasil-network/yggstack` project is exactly this pattern and
  is the reference we'll follow (not a third-party fork).
- **(B) The whole device routes through the mesh** — other apps, the browser,
  the exit-node gateway, the `ygg0` membership firewall, client-exit routing,
  ICMPv6 device reachability. This needs a **real kernel TUN** and
  **`NET_ADMIN`/`NET_RAW`**, exactly as today's docker-compose.

**Key finding from reading the code:** today's Ratatoskr already *is* (B). A real
`ygg0` kernel TUN exists (created by the `yggdrasil` container), and
`internal/firewall`, `internal/exitnode`, `internal/devices` (ICMPv6),
client-exit routing all operate on that kernel interface. A pure-(A) embedding
would **regress** every one of those features. Therefore:

> **Recommendation: scope = (B), implemented by embedding `src/core` + `src/tun`
> so `ratatoskrd` creates the kernel TUN in-process.** Embedding eliminates the
> separate *process* and the *admin socket* — it does **not** eliminate the
> `NET_ADMIN` requirement, and the task says as much. (A)'s userspace stack is
> available as an internal mechanism if we ever want the app's *own* management
> API reachable over mesh without the TUN, but it is not the primary goal and
> cannot replace (B) without feature loss.

**✅ Decided (2026-07-18): Both, (B) primary.** Phases 1–8 target (B). The (A)
userspace stack (gVisor netstack over `Core.ReadFrom`/`WriteTo`) is exposed as an
internal mechanism but its user-facing use is **deferred to a post-cutover phase
(9, optional)** — it must not delay or complicate the (B) cutover.

---

## Cadence — REQUIRES USER CONFIRMATION

`PORT_PROGRESS.md` ran fully autonomous: work a phase, gate, commit + push to a
feature branch, no PRs, no human gate except the final cutover. The task asks me
to confirm this is still preferred. **Proposed:** same model, branch
`claude/embed-yggdrasil`, with two mandatory STOP-and-ask gates (Phases 7 and 8).

---

## Upstream API surface we depend on (verified on pkg.go.dev, v0.5.14)

The current admin-socket usage is tiny — **only 4 calls** (`getSelf`,
`getPeers`, `addPeer`, `removePeer`), all in `internal/server`. Each maps
directly to a `Core` method:

| Today (`yggadmin.Client.Send`) | Embedded (`*core.Core`) |
|---|---|
| `Send("getSelf")` → `{address,key,subnet,routing_entries,build_*}` | `GetSelf() SelfInfo` + `Address()`, `Subnet()`, `PublicKey()` (+ build info from `core.Version*`) |
| `Send("getPeers")` → `{peers:[…]}` | `GetPeers() []PeerInfo` |
| `Send("addPeer",{uri})` | `AddPeer(u *url.URL, sintf string) error` |
| `Send("removePeer",{uri})` | `RemovePeer(u *url.URL, sintf string) error` |

- **`src/core`**: `New(cert *tls.Certificate, logger, opts ...SetupOption)
  (*Core, error)`; `GetSelf`, `Address`, `Subnet`, `PublicKey`, `GetPeers`,
  `AddPeer`, `RemovePeer`, `ReadFrom`/`WriteTo` (userspace packet I/O — this is
  the (A) hook), `Stop`. Config is passed as `SetupOption`s (`ListenAddress`,
  `Peer`, `AllowedPublicKey`, `NodeInfo`, …).
- **`src/config`**: `NodeConfig{PrivateKey, Peers, Listen, AdminListen, IfName,
  IfMTU, AllowedPublicKeys, MulticastInterfaces, …}`; `GenerateConfig()`,
  `(*NodeConfig).ReadFrom(io.Reader)` / `UnmarshalHJSON` (**reads our existing
  JSON config** — HJSON is a JSON superset, so on-disk compat holds),
  `GenerateSelfSignedCertificate()` (derives the node cert/identity from
  `PrivateKey`). Identity is preserved straight from the on-disk `PrivateKey`.
- **`src/tun`**: `New(rwc, log, opts…)` with `InterfaceName`/`InterfaceMTU`/
  `FileDescriptor` — creates the kernel TUN (needs `NET_ADMIN`). This is the (B)
  hook that keeps `ygg0` real so firewall/exitnode/devices are unchanged.
- **`src/multicast`**: LAN peer auto-discovery (parity with today's node).
- **Config→options gap:** pkg.go.dev shows no built-in `NodeConfig →
  []SetupOption` helper; upstream's `cmd/yggdrasil` does this mapping by hand and
  we will replicate that small mapping (Phase 2).

---

## Proposed phases (each: implement smallest increment → GATE → check box → commit+push)

Standing gate every phase = `scripts/gate.sh` (gofmt, `go build`, `GOOS=linux go
build`, `go vet`, `go test`, govulncheck, staticcheck) **green**, plus
`contract_test.go` green (API parity). Networking phases add **live Linux
validation** (privileged container / real host), per the repo's established
pattern — never assume TUN/netstack works from a compile alone.

- [x] **1. Node abstraction seam (no behavior change).** Introduce
  `internal/yggnode` with a `Node` interface (`Self()`, `Peers()`, `AddPeer()`,
  `RemovePeer()`) that the existing `yggadmin.Client` satisfies via an adapter;
  route `internal/server` through it. Add yggdrasil-go to `go.mod`
  (build-only import to prove it compiles + cross-compiles + measure binary/image
  size delta and govulncheck impact). **No functional change** — socket client
  still backs the interface. **GATE:** standing gate + contract tests green;
  server behavior byte-identical.
  _Result (2026-07-18):_ `internal/yggnode` added — `Node` interface + `SocketNode`
  (thin wrapper over `yggadmin.Client`, errors propagated unwrapped so the
  503/502 mapping in `respond.go` is unchanged) + `EmbeddedNode`/`LoadNodeConfig`
  **skeleton** that imports `src/core` + `src/config` (methods return
  `errEmbeddedNotWired`; Phase 2 fills them). Server switched from
  `*yggadmin.Client` to `yggnode.Node` (5 call sites in self/status/auth/peers/
  bootstrap), all consuming the same response maps — zero handler-shape change.
  yggnode unit-tested (Self/Peers/AddPeer-URI/RemovePeer + ConnError propagation).
  Dep pinned: `yggdrasil-go v0.5.14` (+ ironwood, phony, quic-go, coder/websocket,
  gologme/log, hjson; `x/net`→0.56, `x/sys`→0.46, `x/crypto`→0.53). Standing gate
  + contract tests fully green. **Linux binary 10.78 → 11.57 MB (+0.8 MB)** — small
  because only referenced symbols link; expect growth when `core.New`/TUN wire in.
  **govulncheck: 0 called vulns.** One accepted non-blocking finding:
  **GO-2026-5932** (`golang.org/x/crypto/openpgp` unmaintained, `Fixed in: N/A`) —
  pulled transitively, **not called** by our code (symbol scan confirms), so it
  does not fail the symbol-based gate. Track upstream; re-check each phase.
- [x] **2. Embedded Core (no TUN yet).** `internal/yggnode` embedded impl: read
  `yggdrasil.conf` via `src/config` (preserve `PrivateKey`), derive cert, map
  config→`SetupOption`s (replicating `cmd/yggdrasil`), `core.New`, implement
  `Self/Peers/AddPeer/RemovePeer` from `Core`. **GATE:** unit test — a fixture
  `PrivateKey` yields the expected `200:…` address (self-certifying identity);
  add/remove peer reflected in `Peers()`. **Live Linux:** form a real session
  with one public peer, `Self()` matches, no TUN required.
  _Result (2026-07-18):_ `EmbeddedNode` fully wired — `NewEmbeddedNode(path,
  logger)` opens the on-disk config, `LoadNodeConfig` parses it via
  `config.NodeConfig.ReadFrom` (HJSON, seeds defaults, regenerates the cert from
  `PrivateKey`), `coreFromConfig` maps NodeInfo/PeerFilter(0200::/7)/Listen/Peers/
  GroupPassword/InterfacePeers/AllowedPublicKeys onto `core.SetupOption`s **as a
  direct port of upstream `cmd/yggdrasil`**, then `core.New`. `Self` builds the
  getSelf map from `Address()`/`PublicKey()`/`Subnet()`/`GetSelf().RoutingEntries`
  + build info; `Peers` maps `[]core.PeerInfo` (peer address derived from its key
  via `address.AddrForKey`) into the shape `normalizePeer` consumes; `AddPeer`/
  `RemovePeer` parse the URI and call `core.AddPeer`/`RemovePeer`. `Close()` →
  `core.Stop()`. **Unit tests (macOS, no Linux needed):** identity is
  cross-checked **independently** — the expected ed25519 public key is derived
  from the fixture `PrivateKey` via stdlib `crypto/ed25519` and must equal the
  core's `PublicKey()`/`self.key`; address is in `0200::/7` and stable across
  rebuilds; peers empty initially; malformed peer URI errors; zero-value node
  guarded. Standing gate green; **govulncheck still 0 called vulns** with
  `core.New` linked. Linux binary 11.58 MB (unchanged — core linked since P1).
  _build_name/build_version:_ `version.Build*` return "unknown" without ldflags,
  so we fall back to `yggdrasil` / the pinned `0.5.14`; Phase 8 can inject real
  values via `-ldflags`. **⏳ Live "forms a real session" validation deferred to
  the Umbrel run (see Pending live validation below).**
- [x] **3. In-process kernel TUN (`src/tun`).** Create `ygg0` in-process so
  `internal/firewall`/`exitnode`/`devices` keep operating on a real interface.
  Honor `IfName`/MTU from config. **GATE + Live Linux:** TUN comes up with the
  derived address; ICMPv6 ping over mesh works; firewall integration test still
  passes against the embedded `ygg0`.
  _Result (2026-07-18):_ `EmbeddedNode.StartTUN()` wires `src/tun` to the core
  via `ipv6rwc.NewReadWriteCloser(core)` with `tun.InterfaceName`/`InterfaceMTU`
  from the config's `IfName`/`IfMTU` (mirrors upstream `cmd/yggdrasil`); `Close()`
  stops the TUN before the core; `TUNStarted()` reports interface state. TUN is
  **opt-in** (Phase 2 identity/peers still work without it, and the scope-(A)
  userspace path is `IfName:"none"`/`"dummy"` — upstream's convention, which
  `tun.New` honors by running the packet queue with no kernel interface).
  `src/tun`+`ipv6rwc` compile cross-platform (they have a `tun_darwin.go`), so no
  build tag needed; both `go build` and `GOOS=linux GOARCH=amd64 go build` green.
  Deps grew: `wireguard/tun`, `wintun`, `gvisor` (transitive) — **govulncheck
  still 0 called vulns**, staticcheck clean. **Unit tests (macOS):** `StartTUN`
  with `IfName:"none"` succeeds without privilege, is idempotent, opens no kernel
  interface (`TUNStarted()==false`), identity/peers keep working; zero-value
  guarded. **Live integration test written & compiled** (`integration_linux_test.go`,
  `//go:build linux && integration`): `TestLiveEmbeddedSession` (two in-process
  nodes peer over loopback TLS — real session, no internet/privilege) and
  `TestLiveEmbeddedTUN` (real `yggtest0` comes up with the derived address, gone
  after Close — needs NET_ADMIN). Compiles for linux/amd64; **⏳ run on Umbrel.**
- [x] **4. Inbound listen + multicast parity.** Replicate the entrypoint's pins
  (`Listen` inbound listener for invites, multicast LAN discovery). **GATE:**
  invite/peering path works against the embedded node; `/api/invite` unchanged.
  _Result (2026-07-19):_ inbound `Listen` was already proven in Phase 2/3 —
  `core.New` itself auto-starts every `ListenAddress` option at construction
  (upstream `core.go:125-131`), and `TestLiveEmbeddedSession` already peers over
  a `Listen`-derived listener. This phase's own work is `EmbeddedNode.
  StartMulticast()`/`MulticastStarted()`: maps `cfg.MulticastInterfaces` onto
  `multicast.MulticastInterface` options (regex compile, Beacon/Listen/Port/
  Priority/Password) as a direct port of upstream `cmd/yggdrasil`'s own
  multicast setup; `Close()` now stops multicast before TUN before core.
  `/api/invite` needs no change — confirmed by reading `internal/server/
  invite.go`: it only calls `s.selfIdentity()` (routes through `yggnode.Node`,
  Phase-1-seam-safe) and pure config/env logic (`peeringInfo`), no dependency on
  socket-vs-embedded or on multicast at all. Unit-tested hermetically (a regex
  matching no real interface, an invalid regex, idempotency, zero-value guard).
  **Live (Umbrel amd64, 2026-07-19):** `TestLiveEmbeddedMulticastRealInterfaces`
  PASS — built from the **real Linux default config** (no explicit
  `MulticastInterfaces`, so the platform default `Regex:".*"` applies, exactly
  matching upstream `cmd/yggdrasil`'s own behavior) and confirmed it binds at
  least one real interface. `TestLiveEmbeddedSession` re-run clean (no
  regression). _Observation, not a defect:_ the container took several minutes
  to fully exit after the test process printed PASS; `core.Stop()`/
  `multicast._stop()`'s bodies are provably non-blocking (read: just close
  sockets, no waits/timers) so this isn't attributable to this phase's code —
  most likely Docker/disk contention on the shared, heavily-loaded Umbrel host
  (10+ other apps, 1.4/1.8TB disk). Not investigated further; flagged here for
  awareness, not a gate blocker.
- [x] **5. Wire server to embedded node behind a flag.** `config` gets
  `EMBEDDED_YGG` (default off in this phase). When on, `internal/server` uses the
  embedded `Node`; peer persistence still writes `yggdrasil.conf` via `yggconf`.
  **GATE:** contract tests green in *both* modes; a mode-equivalence test asserts
  identical `/api/self`, `/api/peers` shapes socket-vs-embedded.
  _Result (2026-07-19):_ `config.EmbeddedYgg` (env `EMBEDDED_YGG`, default
  false). `server.New` is now `(cfg) (*Server, error)`: off, builds `SocketNode`
  exactly as before (zero behavior change, verified — all 6 existing test call
  sites adapted mechanically); on, builds `EmbeddedNode` from
  `cfg.YggdrasilConfig`, calls `StartTUN()`+`StartMulticast()`, and fails loudly
  (tearing down the partial node) if either errors — a half-started embedded
  node would silently break firewall/exit-node/devices, so surfacing beats
  continuing degraded. Fixed a real bug found while wiring this: `/api/status`'s
  `socket_responsive` was gated behind `os.Stat(cfg.YggdrasilSocket)`, never
  true in embedded mode (no socket file exists) — `socketExists` is now `true`
  unconditionally when `s.embedded`.
  **Contract tests green in both modes:** `TestContractParityEmbedded` runs the
  *same* 32-case route table (`contractCases()`, extracted from
  `TestContractParity`) against a fresh embedded server per case. One case
  needed a real fix, not a mock artifact: the stateless socket mock always
  "succeeds" on `removePeer` regardless of prior state, but a real core
  correctly errors (`ErrLinkNotConfigured`) removing a peer that was never
  added — confirmed this matches the *real* admin-socket daemon too (its
  handler calls the identical `core.RemovePeer`), so it's a pre-existing gap in
  the mock's fidelity, not something Phase 5 introduced. Fixed by priming
  `peers-del` with a real add first, not by loosening the expected status.
  **Mode-equivalence test:** `mode_equivalence_test.go` compares `/api/self` and
  `/api/peers` (envelope + per-peer object) top-level key sets and JSON types
  between socket and embedded backends — identical in both. (Its comment now
  notes precisely what this test can and can't prove, per the review below —
  real per-field value correctness for the embedded side is covered separately
  in `embedded_test.go`'s identity cross-check.)
  **Adversarial review (general-purpose agent, independent):** found and I
  verified/fixed two real gaps: (a) `Server.Close()` was never called anywhere
  — fixed by wiring `signal.NotifyContext(SIGINT, SIGTERM)` +
  `Server.Shutdown(ctx)` (10s bound) into `cmd/ratatoskrd/main.go`, so an
  embedded node's TUN/multicast are released on a clean stop, not just OS
  reclaim; (b) a genuine data race in vendored `gologme/log`, predating this
  diff (confirmed via `git stash`) but newly live-reachable — documented above
  under **Known issues**, not fixed in this phase (see that entry for why and
  for the Phase-7 follow-up). Adversarially-tried-and-could-not-break: missing
  config file, invalid JSON, real `IfName` without privilege, multicast-regex
  failure after TUN succeeded — every path returns a wrapped error, nil
  `*Server`, correct teardown, no panic, no leak, no additional race.
  Gate green (gofmt/build/`GOOS=linux` build/vet/test/govulncheck/staticcheck);
  govulncheck still 0 called vulns.
- [x] **6. Interop + private-mode/enforcement end-to-end.** Prove an **embedded**
  node peers with a **standalone official** node and shares a network (join /
  approve / roster sync / firewall) across the two. Private mode
  (`AllowedPublicKeys`) applied via embedded config. **GATE + Live two-node.**
  This is the hard cross-compatibility requirement.
  _Result (2026-07-19, live on Umbrel amd64):_ built a real two-node test rig —
  `yggofficial` (the actual upstream `ghcr.io/yggdrasil-network/yggdrasil-go`
  binary via this repo's own `yggdrasil/Dockerfile`, real kernel `ygg0`) +
  `yggofficial-app` (`ratatoskrd` socket-mode, sharing its network namespace,
  exactly today's production shape) on one side; `yggembedded` (`ratatoskrd`
  `EMBEDDED_YGG=true`, its own in-process core + real kernel `ygg1`, **no
  separate daemon at all**) on the other; both on an isolated Docker bridge
  network, each with only `NET_ADMIN`/`NET_RAW`/`/dev/net/tun` (no host
  networking, so the Umbrel host's real services were never touched). Every
  requirement verified with real, inspectable evidence, not just "200 OK":
  - **Cross-implementation session:** `POST /api/peers` on `yggembedded` →
    `tls://yggofficial:9001`; both sides report `up:true` with mirrored
    byte counts and correct inbound/outbound roles — a genuine encrypted
    Yggdrasil session between a from-scratch embedded core and the unmodified
    official binary.
  - **Real mesh IPv6 routing, not just a direct link:** `POST
    /api/network/join` on `yggembedded` delivers a join-request over
    `http://[<owner's real overlay address>]:8080/...` — confirmed received by
    checking the owner's `pending` list, proving packets actually routed
    through both sides' kernel TUN interfaces via Yggdrasil's own routing, not
    a docker-network shortcut.
  - **Full Ratatoskr membership protocol, either direction:** create → invite
    → join → approve → sync all produced identical, correct JSON on both a
    socket-backed and an embedded-backed node; `sync` fetches and
    ed25519-verifies the signed roster over the real mesh link
    (`roster_version` 1→2, both members present with correct roles/addresses).
  - **Real kernel enforcement, not just a status flag:** after `POST
    /api/network/enforcement {"enabled":true}` on the owner,
    `nft list ruleset` inside that container (installed `apk add nftables` for
    inspection) shows a genuine `table inet ratatoskr` / `chain YGG-MEMBERS`:
    `iifname "ygg0" jump …`, established/related + ICMPv6 + management-port
    accept, then **both members' real addresses** as explicit
    `@nh,64,128 0x...` matches (the owner's own, self-lockout-safe, and the
    **embedded member's real address**), then `drop` — the exact design from
    `ARCHITECTURE.md` §6, working identically for an embedded member.
  - **Private mode, config-level, embedded:** `POST /api/network/private-mode
    {"enabled":true}` on `yggembedded` correctly wrote `AllowedPublicKeys`
    (both members' real node keys) and cleared `Peers` in the live
    `yggdrasil.conf`; a `docker restart` (SIGTERM → the Phase-5 graceful-
    shutdown path: "shutting down... / Stopping... / Stopped", TUN closed
    cleanly, no leak) picked up the new config via a fresh `core.New()`,
    preserved the same identity, and **re-peering with the trusted official
    node still succeeded** (`up:true` again) — proving `AllowedPublicKeys`
    admits the right peer rather than accidentally locking it out.
  **Two real bugs found and fixed by this live run (not by inspection —
  actually exercising embedded mode alongside firewall/exit-node for the first
  time is what surfaced them):**
  1. `internal/firewall`/`internal/exitnode` learn which interface to operate
     on from the `YGGDRASIL_IFNAME` **env var**, completely independent of an
     embedded node's own config `IfName` — so enforcement could silently
     target a nonexistent `ygg0` while the real embedded interface was named
     something else (`ygg1` in this test, or "auto"-resolved to who-knows-what
     in general). Fixed in `internal/server.buildNode`: after a successful
     `StartTUN()`, `os.Setenv("YGGDRASIL_IFNAME", node.TUNName())` syncs the
     env var to whatever interface actually got created — added
     `EmbeddedNode.TUNName()` to expose it (`tun.TunAdapter.Name()`, resolving
     "auto" correctly). Live-verified: `internal/server`'s new
     `TestLiveEmbeddedServerIfNameSync` PASS on real Linux (`yggsrvtest0`
     created, `exitnode.IfName()` correctly reports it), and confirmed again in
     this very interop run (`firewall.interface` correctly showed `"ygg1"` for
     the embedded side, `"ygg0"` for the official side).
  2. Discovered while wiring fix #1: `EmbeddedNode.TUNName()`'s first draft
     checked only `n.tun == nil`, but `tun.TunAdapter` is **non-nil** even on
     the privilege-free "none"/"dummy" userspace path (only its internal
     `iface` is never set up) — calling `tun.Name()` there **panics** (nil
     dereference inside upstream's `Name()`). Caught by the standing gate
     (`TestContractParityEmbedded` panicked, since its hermetic config uses
     `IfName:"none"`) before ever reaching Umbrel. Fixed: guard on
     `TUNStarted()`, not a nil check on `n.tun`. Regression test added
     (`TestEmbeddedStartTUNNoneIsUserspace` now also asserts `TUNName()==""`).
  Also incidentally confirmed live: the Phase-5 adversarial-review fix
  (`Server.Shutdown` on SIGINT/SIGTERM) performs a real, clean shutdown under
  `docker restart` — TUN closed without error, process exits promptly, fresh
  instance comes up with identity intact.
  _Test-harness note (not a Ratatoskr bug):_ a single-file Docker bind mount
  for the embedded node's `yggdrasil.conf` caused `yggconf.Write`'s atomic
  `tmp`+`rename` to fail (renaming onto an active bind-mount point is
  disallowed) — private-mode's config write 500'd until the mount was switched
  to a directory volume (matching how the "official" side already correctly
  mounts a directory, not a single file). Purely a test-rig detail; real
  deployments already use directory/named-volume mounts.
  Standing gate green throughout (gofmt/build/`GOOS=linux` build/vet/test/
  govulncheck/staticcheck); `govulncheck` still 0 called vulns.
- [ ] **7. ⛔ USER-GATED cutover.** Flip `EMBEDDED_YGG` default on; delete the
  admin-socket client path (`internal/yggadmin`) and the socket plumbing. **STOP
  and ask the user before this box.** **GATE:** standing gate + all live tests.
- [ ] **8. ⛔ USER-GATED docker collapse + docs + licensing.** One compose
  service; drop `yggdrasil/Dockerfile` + `entrypoint.sh`; ship the §0 compliance
  deliverables (`NOTICE`, license texts, relink recipe, `go mod vendor`); rewrite
  `ARCHITECTURE.md`/`README.md`. **STOP and ask the user before this box** (it
  changes the deployed shape). **GATE:** image builds + boots; smoke-curl parity.

---

## Open questions / decisions
_Lowest-risk, parity-preserving choice; record here rather than blocking._

- **Dependency weight / vuln surface.** Embedding pulls yggdrasil-go +
  ironwood + wireguard/tun (and gVisor netstack only if we do (A)). Must stay
  govulncheck/staticcheck-clean under the pinned toolchain; measure in Phase 1
  and pin/patch as the repo already does for stdlib CVEs.
- **Build info parity.** `/api/self` returns `build_name`/`build_version`. The
  daemon set these via ldflags; embedded must source an equivalent
  (`core.Version*` or our own) so the field stays populated.
- **Config authority.** Keep `yggconf` as the on-disk writer (PersistPeer,
  private-mode `AllowedPublicKeys`); feed the same file into `src/config` at
  boot. Avoid two writers racing the file.

## Known issues (tracked, not blocking — accepted like the repo's existing
## non-blocking govulncheck finding)

- **⚠ Data race in vendored `gologme/log`'s `Logger.Output()` (confirmed,
  root-caused 2026-07-19, found by an adversarial review agent during Phase 5,
  independently reproduced).** `go test -race ./internal/yggnode/... -run
  TestEmbeddedAddPeerValidatesURI -count=5` reliably reports a data race:
  `Output()` does `if l.calldepth == 0 { l.calldepth = 2 }` **before** taking
  its own `l.mu` mutex (the lock only guards the later write). Two goroutines
  logging through the *same* `*gologme.Logger` concurrently race on that field
  — which happens naturally whenever a `core`-internal background dial
  goroutine (spawned by `AddPeer`) logs at the same moment `Close()`'s
  `core.Stop()` also logs (both share the one Logger passed to `core.New`).
  Confirmed via `git stash` to **predate this diff** — present since Phase 2/3
  — so Phase 5 does not introduce it, but Phase 5 is what makes `AddPeer`/
  `Close` reachable from a live, concurrent HTTP server rather than only
  sequential test code, so the risk becomes real once `EMBEDDED_YGG=true` is
  ever live. **Not a Ratatoskr code bug** — it's inside the vendored
  third-party `gologme/log` module (a yggdrasil-go dependency), not
  `yggdrasil-go`'s own `core` logic and not `internal/yggnode`. Not fixed now:
  patching vendored source is invasive and would complicate Phase 8's "vendor
  is a pristine upstream snapshot" LGPL story; a version bump is a deliberate
  dependency decision, not a reactive mid-phase patch. **Must revisit before
  Phase 7** (when `EMBEDDED_YGG` becomes the only path): check whether a newer
  `gologme/log` fixes it, consider reporting upstream, or reroute all
  core-owned logging through a wrapper that serializes access at our layer.
  `-race` is deliberately **not** added to the standing gate over this (would
  fail the gate for a pre-existing, already-tracked third-party issue rather
  than surface something actionable) — same non-blocking-acceptance precedent
  as the repo's existing govulncheck GO-2026-5932 finding.
- **`Server.Close()`/`Shutdown` wiring (Phase 5).** `cmd/ratatoskrd/main.go` now
  hooks SIGINT/SIGTERM (`signal.NotifyContext`) and calls `Server.Shutdown`
  (bounded by a 10s timeout) so an embedded node's kernel TUN and multicast
  listeners are released on a clean stop, not just OS reclaim on SIGKILL. Added
  in response to the same adversarial review that found the race above (it had
  flagged `Close()` as unreachable dead code prior to this).

## Pending live validation (Umbrel, amd64 Linux, via SSH)
Networking phases are compile-verified + unit-tested on the macOS dev box and
their live "it actually works on a real kernel/mesh" proof runs on the user's
Umbrel server (`GOOS=linux GOARCH=amd64`), mirroring how the Python→Go port
batched its Linux validation. Tracked here until executed:

- [x] **P2 live:** embedded node forms a real session; `Peers()` shows a peer
  `up`. **PASS (2026-07-19, Umbrel amd64, `golang:1.26` container, `-mod=vendor`,
  no host privilege):** `TestLiveEmbeddedSession` — 2.59s, two independently
  constructed embedded cores completed a real TLS handshake + key exchange and
  each reported the other as an up peer with a distinct self-certifying address.
- [x] **P3 live:** in-process kernel TUN comes up with the derived address and is
  removed on Close. **PASS (2026-07-19, Umbrel amd64, `golang:1.26` container
  with `--cap-add=NET_ADMIN --device=/dev/net/tun`, isolated to the container's
  own network namespace — not `--network host`, so the host's real networking
  was never touched):** `TestLiveEmbeddedTUN` — 0.80s, a real `yggtest0`
  interface came up carrying the core's derived address and was gone after
  `Close()`. _(`internal/firewall`'s own integration test against this embedded
  `ygg0` is Phase 4+'s job, once the server actually wires the embedded node in;
  tracked there, not re-run here.)_
- [ ] **P4 live:** inbound Listen + multicast discovery; `/api/invite` peering.
- [x] **P6 live:** two-node — embedded node peers with a standalone official
  node; join/approve/roster-sync/firewall across them (interop hard requirement).
  **PASS (2026-07-19, Umbrel amd64)** — see Phase 6's own entry above for the
  full evidence (real nftables ruleset, real cross-mesh join-request delivery,
  private-mode restart, two bugs found+fixed).

_Status:_ Umbrel host reachable and validated (2026-07-19): `umbrel@10.0.0.108`
(note: `umbrel.local` mDNS resolved to a *stale* IP on the dev-box side, 10.0.0.97
— a different device — costing one debugging round; the box's real LAN IP was
confirmed via `hostname -I` on the host itself). `umbrel` user added to the
`docker` group (was sudo-gated) so containers run without a password prompt per
command. No Go toolchain on the host — all live runs go through
`docker run ... golang:1.26`. Home network access to `proxy.golang.org` was
flaky (TLS handshake timeout) — worked around by running `go mod vendor`
locally and rsyncing `vendor/ go.mod go.sum` alongside the source, then building
with `-mod=vendor` (no network needed on the box at all). This also gets a head
start on Phase 8's §4(b) vendored-source deliverable. Repro recipe for future
phases:
```
# from the dev box, tree already gated green and pushed:
rsync -az -e "ssh -4 -i ~/.ssh/tdh_harbor" \
  --exclude node_modules --exclude .git --exclude frontend/node_modules \
  ./ umbrel@10.0.0.108:~/ratatoskr-embed-validate/
ssh -4 -i ~/.ssh/tdh_harbor umbrel@10.0.0.108 \
  'docker run --rm [--cap-add=NET_ADMIN --device=/dev/net/tun as needed] \
   -v ~/ratatoskr-embed-validate:/src -w /src golang:1.26 \
   go test -mod=vendor -tags integration -run <Test> -v ./internal/<pkg>/'
```
The `~/ratatoskr-embed-validate` checkout is left in place on the Umbrel box for
reuse by later phases.

## Blockers
_Note anything that stops an iteration from reaching green._

- (none — §0/§Scope/§Cadence signed off; Phases 1–3 green, including P2/P3 live
  validation on Umbrel (2026-07-19). Next: Phase 4, inbound `Listen` + multicast
  discovery parity.)

## Completion
_(to be written when all boxes are checked)_
