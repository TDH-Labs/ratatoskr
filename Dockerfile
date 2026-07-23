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
ENTRYPOINT ["/usr/local/bin/ratatoskrd"]
