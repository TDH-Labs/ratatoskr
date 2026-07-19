package ipv4block

import (
	"net"
	"net/url"
	"sort"
)

// PeerAddr is a peer's live underlay (carrier) IPv4 address — not to be
// confused with a Yggdrasil overlay address (which is IPv6, derived from the
// peer's public key). Source is the original uri host, kept for logging/
// debugging and for surfacing unresolved hostnames in status output.
type PeerAddr struct {
	IP     net.IP
	Source string
}

// ExtractPeerIPv4s parses a raw admin-socket-shaped getPeers response
// ({"peers": [{"uri": "tls://1.2.3.4:9001", ...}, ...]}, tolerating the
// "remote" field alias the same way internal/server's normalizePeer does)
// and returns the literal IPv4 addresses found in each peer's uri host.
//
// Both up and down peers are included — a peer that's reconnecting still
// needs its dial attempts to reach the allow-list, and excluding "down" peers
// would prevent them from ever reconnecting once the kill switch is active.
//
// IPv6 hosts are skipped (this feature is IPv4-only by definition — IPv6
// peers are unaffected by an IPv4 kill switch in the first place). Hosts that
// don't parse as a literal IP (i.e. peers configured by hostname) are also
// skipped, NOT resolved — resolving at rule-apply time risks the exact
// failure mode this feature must avoid: if DNS returns a different address
// than the one actually in use for the live connection, the allow-list would
// be wrong at the worst possible moment. Skipped hostnames are returned
// separately so a caller can surface them for operator visibility.
func ExtractPeerIPv4s(raw map[string]any) (peers []PeerAddr, unresolvedHosts []string) {
	list, _ := raw["peers"].([]any)
	seenHost := make(map[string]struct{})
	for _, entry := range list {
		p, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		uri := pickString(p, "uri", "remote")
		if uri == "" {
			continue
		}
		host := hostFromURI(uri)
		if host == "" {
			continue
		}
		ip := net.ParseIP(host)
		switch {
		case ip == nil:
			// Not a literal IP at all — a hostname.
			if _, dup := seenHost[host]; !dup {
				seenHost[host] = struct{}{}
				unresolvedHosts = append(unresolvedHosts, host)
			}
		case ip.To4() != nil:
			peers = append(peers, PeerAddr{IP: ip.To4(), Source: uri})
		default:
			// A literal IPv6 address — out of scope for an IPv4 block.
		}
	}
	sort.Strings(unresolvedHosts)
	return peers, unresolvedHosts
}

// hostFromURI extracts the host (no port, no brackets) from a peering URI
// such as "tls://1.2.3.4:9001" or "tls://[2001:db8::1]:9001". Returns "" if
// the URI doesn't parse or has no host — never panics on malformed input.
func hostFromURI(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// pickString returns the first non-empty string field found among keys.
func pickString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}
