#!/usr/bin/env bash
#
# Standing gate for the Ratatoskr Go backend port — run on every phase before
# checking a box in PORT_PROGRESS.md. Portable and repo-local: needs only the
# Go toolchain plus two pinned analyzers (no Docker, no external services), so
# it runs the same on a dev box or an ephemeral CI container.
#
# A deeper security layer (semgrep / gitleaks / trivy, via VibeHard's gate
# functions, scoped to the Go packages) runs out-of-band on the dev machine —
# see PORT_PROGRESS.md "Gate" section. It is intentionally NOT wired in here:
# it needs Docker + a local VibeHard checkout that CI won't have.
set -euo pipefail
cd "$(dirname "$0")/.."

GOVULNCHECK="golang.org/x/vuln/cmd/govulncheck@v1.5.0"
STATICCHECK="honnef.co/go/tools/cmd/staticcheck@v0.7.0"

step() { printf '\n== %s ==\n' "$1"; shift; "$@"; }

printf '\n== gofmt ==\n'
# Exclude vendor/ (third-party source, not ours to reformat) and node_modules/
# (frontend tooling, not Go) — matches how `go build ./...`/`go vet ./...`
# already treat vendor/ as opaque.
unformatted=$(gofmt -l $(find . \( -path ./vendor -o -path ./node_modules \) -prune -o -name '*.go' -print))
if [ -n "$unformatted" ]; then
  echo "needs gofmt:"; echo "$unformatted"; exit 1
fi
echo "clean"

step "go build"    go build ./...
# Cross-compile so the Linux-only paths (firewall netlink, exit-node routing)
# are compile-verified even when the gate runs on a non-Linux dev box.
step "go build linux" env CGO_ENABLED=0 GOOS=linux go build ./...
step "go vet"      go vet ./...
step "go test"     go test ./...
step "govulncheck" go run "$GOVULNCHECK" ./...
step "staticcheck" go run "$STATICCHECK" ./...

printf '\n✅ ALL GATES GREEN\n'
