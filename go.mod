module github.com/tdhlabs/ratatoskr

go 1.22

// Pin a patched toolchain: go1.26.2 stdlib carries GO-2026-5037 (crypto/x509)
// and GO-2026-4971 (net), both reachable from the server. Bump as new stdlib
// advisories land and govulncheck flags them.
toolchain go1.26.4
