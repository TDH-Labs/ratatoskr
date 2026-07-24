package server

import (
	"fmt"
	"net/url"
)

// maxPeerURILen bounds a peer URI's length before it reaches the admin
// socket or gets persisted to yggdrasil.conf. Real peer URIs are well under
// 100 bytes (scheme + host + port, optionally a key/SNI query string); this
// is generous headroom, not a realistic ceiling.
const maxPeerURILen = 512

// yggdrasilPeerSchemes are the transport schemes Yggdrasil's peering accepts.
// "unix" is deliberately excluded: Yggdrasil peering is inherently
// over-the-wire, and a unix-socket peer target would let a caller point this
// node's peering at an arbitrary local socket path.
var yggdrasilPeerSchemes = map[string]bool{
	"tcp": true, "tls": true, "quic": true,
	"ws": true, "wss": true, "sctp": true,
}

// validatePeerURI is a defense-in-depth check on a peer URI before it's sent
// to the admin socket and persisted to disk: bounded length, no control
// characters, a supported scheme, and (scheme-appropriate) a non-empty
// host or path. It intentionally doesn't replicate Yggdrasil's full URI
// grammar (e.g. it doesn't validate the optional ?key=/sni= query params) —
// the goal is rejecting malformed/oversized/garbage input, not being the
// authority on what Yggdrasil itself will accept.
func validatePeerURI(uri string) error {
	if uri == "" {
		return fmt.Errorf(`missing "uri"`)
	}
	if len(uri) > maxPeerURILen {
		return fmt.Errorf("uri exceeds %d bytes", maxPeerURILen)
	}
	for _, r := range uri {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("uri contains control characters")
		}
	}
	u, err := url.Parse(uri)
	if err != nil {
		return fmt.Errorf("invalid uri: %w", err)
	}
	if !yggdrasilPeerSchemes[u.Scheme] {
		return fmt.Errorf("unsupported peer scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("uri missing host")
	}
	return nil
}
