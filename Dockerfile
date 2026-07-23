# Multi-stage build for Ratatoskr — a single static Go binary that serves the
# Next.js static export. No Python runtime; the Go backend drives nftables,
# netlink routing, and ICMPv6 directly (no iptables/iproute2/ping subprocesses),
# so the runtime image needs none of those packages.

# ---- Stage 1: build the static frontend export (frontend/out) ----
# Digest-pinned (not a floating tag) so a rebuild doesn't silently adopt a
# poisoned/mutated tag. Resolved from node:20-alpine on 2026-07-22; bump
# deliberately, not automatically.
FROM node:20-alpine@sha256:fb4cd12c85ee03686f6af5362a0b0d56d50c58a04632e6c0fb8363f609372293 AS frontend-builder
WORKDIR /build
COPY package.json package-lock.json ./
COPY frontend/ ./frontend/
# --ignore-scripts: a Next.js build needs no dependency lifecycle scripts, and
# without this every transitive dep's preinstall/install/postinstall runs
# arbitrary code in the build container — the standard supply-chain foothold
# for a compromised or typosquatted package.
RUN npm ci --ignore-scripts
RUN npm run build

# ---- Stage 2: build the Go backend binary ----
# Digest-pinned; resolved from golang:1.26 on 2026-07-22.
FROM golang:1.26@sha256:3aff6657219a4d9c14e27fb1d8976c49c29fddb70ba835014f477e1c70636647 AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
# Static, stripped binary for a minimal final image.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/ratatoskrd ./cmd/ratatoskrd

# ---- Stage 3: minimal runtime ----
# distroless static ships CA certs (for the public-peers / public-IP HTTPS
# lookups) and nothing else. nftables/netlink/ICMPv6 are kernel syscalls gated
# by NET_ADMIN/NET_RAW (granted in docker-compose), so no userspace tools are
# required. Digest-pinned; resolved from static-debian12:latest on 2026-07-22.
#
# NOT the :nonroot variant — live-tested (docker run against a real yggdrasil
# admin socket) and confirmed it breaks the app entirely: the socket is
# created 0660 root:root by the yggdrasil container, so the nonroot image's
# UID 65532 gets "permission denied" on every admin-socket call (every /api
# route). Both containers must keep running as root so they can share that
# socket; nonroot here is a functional regression, not a hardening win.
FROM gcr.io/distroless/static-debian12@sha256:a9fcaedd4c9b59e12dd65d954f0b5044f19b0647a8a3712e77205df9e7b102cd
WORKDIR /app
COPY --from=go-builder /out/ratatoskrd /usr/local/bin/ratatoskrd
COPY --from=frontend-builder /build/frontend/out ./frontend/out
ENV FRONTEND_BUILD_DIR=/app/frontend/out
EXPOSE 8080
EXPOSE 8081

# semgrep's missing-user-entrypoint fires here. Running non-root was
# investigated properly rather than waved off, and the conclusion is that it
# buys nothing in THIS architecture while costing real hardening. Measured, not
# assumed:
#
#  - Docker's cap_add does not survive the drop to a non-root UID. A process at
#    UID 65532 with --cap-add NET_ADMIN,NET_RAW reports CapPrm/CapEff = 0, vs.
#    0x3000 as root. A bare USER line would therefore break every nftables /
#    netlink / ICMPv6 call in the app, silently, at runtime.
#  - That IS fixable: `setcap cap_net_admin,cap_net_raw=eip` on the binary in a
#    builder stage survives COPY --from (verified: the xattr is preserved), and
#    a non-root process then gets CapEff = 0x3000 back.
#  - But the app must also READ AND WRITE /etc/yggdrasil/yggdrasil.conf, which
#    the node container creates 0600 root:root because it holds the node's
#    PrivateKey. Non-root means making that file group-readable — weakening the
#    exact protection on the most sensitive file we have, to enable this.
#
# Net effect on an attacker with code execution in this container: today they
# are UID 0 with NET_ADMIN in the host network namespace and can read the
# PrivateKey. Non-root they are UID 65532 with NET_ADMIN in the host network
# namespace and can read the PrivateKey (because we just made it group
# readable). Identical on both things that matter; the only delta is writes to
# root-owned paths inside a rootfs that is already read_only. That is not a
# trade worth a weaker key file plus setcap plumbing that breaks confusingly the
# first time someone refactors this file.
#
# What actually reduces blast radius here is the compose hardening (cap_drop
# ALL + exactly two adds, no-new-privileges, read_only, tmpfs) and the fact
# that the app can no longer be driven by an unauthenticated caller.
# Re-evaluate if the admin socket and config ever move off root ownership.
# nosemgrep: dockerfile.security.missing-user-entrypoint.missing-user-entrypoint
ENTRYPOINT ["/usr/local/bin/ratatoskrd"]
