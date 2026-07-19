module github.com/tdhlabs/ratatoskr

go 1.25.0

// Pin a patched toolchain: go1.26.2 stdlib carried GO-2026-5037 (crypto/x509)
// and GO-2026-4971 (net); go1.26.4 carried GO-2026-5856 (crypto/tls) and
// GO-2026-4970 (os), both reachable from the server. Bump as new stdlib
// advisories land and govulncheck flags them.
toolchain go1.26.5

require (
	github.com/gologme/log v1.3.0
	github.com/google/nftables v0.3.0
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/vishvananda/netlink v1.3.1
	github.com/yggdrasil-network/yggdrasil-go v0.5.14
	golang.org/x/net v0.56.0
	golang.org/x/sys v0.46.0
)

require (
	github.com/Arceliar/ironwood v0.0.0-20260613025018-d50055b11f5e // indirect
	github.com/Arceliar/phony v0.0.0-20220903101357-530938a4b13d // indirect
	github.com/bits-and-blooms/bitset v1.24.5 // indirect
	github.com/bits-and-blooms/bloom/v3 v3.7.1 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/google/go-cmp v0.6.0 // indirect
	github.com/hjson/hjson-go/v4 v4.6.0 // indirect
	github.com/mdlayher/netlink v1.7.3-0.20250113171957-fbb4dce95f42 // indirect
	github.com/mdlayher/socket v0.5.0 // indirect
	github.com/quic-go/quic-go v0.60.0 // indirect
	github.com/vishvananda/netns v0.0.5 // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/crypto v0.53.0 // indirect
	golang.org/x/sync v0.21.0 // indirect
	golang.org/x/text v0.38.0 // indirect
	golang.zx2c4.com/wintun v0.0.0-20230126152724-0fa3db229ce2 // indirect
	golang.zx2c4.com/wireguard v0.0.0-20260522210424-ecfc5a8d5446 // indirect
	golang.zx2c4.com/wireguard/windows v1.0.1 // indirect
)
