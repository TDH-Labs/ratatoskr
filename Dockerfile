# Multi-stage build for Ratatoskr — a single static Go binary that serves the
# Next.js static export. No Python runtime; the Go backend drives nftables,
# netlink routing, and ICMPv6 directly (no iptables/iproute2/ping subprocesses),
# so the runtime image needs none of those packages.

# ---- Stage 1: build the static frontend export (frontend/out) ----
FROM node:20-alpine AS frontend-builder
WORKDIR /build
COPY package.json package-lock.json ./
COPY frontend/ ./frontend/
RUN npm ci
RUN npm run build

# ---- Stage 2: build the Go backend binary ----
FROM golang:1.26 AS go-builder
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
# required.
FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=go-builder /out/ratatoskrd /usr/local/bin/ratatoskrd
COPY --from=frontend-builder /build/frontend/out ./frontend/out
ENV FRONTEND_BUILD_DIR=/app/frontend/out
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ratatoskrd"]
