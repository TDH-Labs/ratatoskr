module github.com/tdhlabs/ratatoskr

go 1.25.0

// Pin a patched toolchain: go1.26.2 stdlib carried GO-2026-5037 (crypto/x509)
// and GO-2026-4971 (net); go1.26.4 carried GO-2026-5856 (crypto/tls) and
// GO-2026-4970 (os), both reachable from the server. Bump as new stdlib
// advisories land and govulncheck flags them.
toolchain go1.26.5

require (
	github.com/google/nftables v0.3.0
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/vishvananda/netlink v1.3.1
	golang.org/x/crypto v0.54.0
	golang.org/x/net v0.56.0
	golang.org/x/sys v0.47.0
	golang.org/x/time v0.15.0
)

require (
	github.com/google/go-cmp v0.6.0 // indirect
	github.com/mdlayher/netlink v1.7.3-0.20250113171957-fbb4dce95f42 // indirect
	github.com/mdlayher/socket v0.5.0 // indirect
	github.com/vishvananda/netns v0.0.5 // indirect
	golang.org/x/sync v0.6.0 // indirect
)
