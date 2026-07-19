package ipv4block

import (
	"reflect"
	"testing"
)

func TestExtractPeerIPv4sLiteralIncluded(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "tls://203.0.113.5:9001", "up": true},
		},
	}
	peers, unresolved := ExtractPeerIPv4s(raw)
	if len(peers) != 1 {
		t.Fatalf("peers = %d, want 1", len(peers))
	}
	if peers[0].IP.String() != "203.0.113.5" {
		t.Errorf("IP = %s, want 203.0.113.5", peers[0].IP)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %v, want none", unresolved)
	}
}

func TestExtractPeerIPv4sIPv6Skipped(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "tls://[2001:db8::1]:9001"},
		},
	}
	peers, unresolved := ExtractPeerIPv4s(raw)
	if len(peers) != 0 {
		t.Errorf("peers = %d, want 0 (IPv6 out of scope)", len(peers))
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %v, want none (IPv6 is not a hostname)", unresolved)
	}
}

func TestExtractPeerIPv4sHostnameSkippedAndSurfaced(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "tls://peer.example.com:9001"},
		},
	}
	peers, unresolved := ExtractPeerIPv4s(raw)
	if len(peers) != 0 {
		t.Errorf("peers = %d, want 0 (hostname not resolved)", len(peers))
	}
	if !reflect.DeepEqual(unresolved, []string{"peer.example.com"}) {
		t.Errorf("unresolved = %v, want [peer.example.com]", unresolved)
	}
}

func TestExtractPeerIPv4sMalformedDoesNotPanic(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "://not a uri"},
			map[string]any{"uri": ""},
			map[string]any{},
			"not even a map",
			nil,
		},
	}
	peers, unresolved := ExtractPeerIPv4s(raw)
	if len(peers) != 0 || len(unresolved) != 0 {
		t.Errorf("expected everything skipped cleanly, got peers=%v unresolved=%v", peers, unresolved)
	}
}

func TestExtractPeerIPv4sMissingPeersKey(t *testing.T) {
	peers, unresolved := ExtractPeerIPv4s(map[string]any{})
	if peers != nil || unresolved != nil {
		t.Errorf("expected nil/nil for a response with no peers key, got %v / %v", peers, unresolved)
	}
}

func TestExtractPeerIPv4sRemoteAlias(t *testing.T) {
	// Some Yggdrasil versions emit "remote" instead of "uri" — same fallback
	// normalizePeer already uses.
	raw := map[string]any{
		"peers": []any{
			map[string]any{"remote": "tls://198.51.100.7:9001"},
		},
	}
	peers, _ := ExtractPeerIPv4s(raw)
	if len(peers) != 1 || peers[0].IP.String() != "198.51.100.7" {
		t.Errorf("peers = %v, want one peer at 198.51.100.7", peers)
	}
}

func TestExtractPeerIPv4sIncludesDownPeers(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "tls://203.0.113.5:9001", "up": false},
		},
	}
	peers, _ := ExtractPeerIPv4s(raw)
	if len(peers) != 1 {
		t.Fatalf("down peers must still be allow-listed so they can reconnect; got %d", len(peers))
	}
}

func TestExtractPeerIPv4sDedupesUnresolvedHosts(t *testing.T) {
	raw := map[string]any{
		"peers": []any{
			map[string]any{"uri": "tls://dup.example.com:9001"},
			map[string]any{"uri": "tls://dup.example.com:9002"},
		},
	}
	_, unresolved := ExtractPeerIPv4s(raw)
	if len(unresolved) != 1 {
		t.Errorf("unresolved = %v, want a single deduped entry", unresolved)
	}
}
