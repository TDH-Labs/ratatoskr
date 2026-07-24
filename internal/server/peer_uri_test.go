package server

import (
	"strings"
	"testing"
)

// TestValidatePeerURI is a regression test for a pen-test finding: peer URIs
// reached the admin socket and yggconf.PersistPeer with no format/length
// validation at all.
func TestValidatePeerURI(t *testing.T) {
	valid := []string{
		"tcp://example.com:9001",
		"tls://198.51.100.7:9001",
		"tls://[2001:db8::1]:9001",
		"quic://example.com:9001",
		"ws://example.com:9001/path",
		"wss://example.com:9001/path",
		"tls://example.com:9001?key=abcd1234",
	}
	for _, uri := range valid {
		if err := validatePeerURI(uri); err != nil {
			t.Errorf("validatePeerURI(%q) = %v, want nil", uri, err)
		}
	}

	invalid := []struct {
		uri    string
		reason string
	}{
		{"", "empty"},
		{"   ", "empty after trim would still fail scheme parse"},
		{"javascript:alert(1)", "unsupported scheme"},
		{"file:///etc/passwd", "unsupported scheme"},
		{"http://example.com", "unsupported scheme (not a peering transport)"},
		{"not-a-uri-at-all", "no scheme"},
		{"tcp://", "missing host"},
		{"tcp://example.com:9001\nEvilHeader: injected", "control character (newline)"},
		{"tcp://example.com:9001\x00", "control character (NUL)"},
		{"tcp://" + strings.Repeat("a", 600) + ":9001", "exceeds max length"},
		{"unix:///var/run/yggdrasil.sock", "unix scheme dropped: peering is over-the-wire only"},
	}
	for _, tc := range invalid {
		if err := validatePeerURI(tc.uri); err == nil {
			t.Errorf("validatePeerURI(%q) = nil, want error (%s)", tc.uri, tc.reason)
		}
	}
}
