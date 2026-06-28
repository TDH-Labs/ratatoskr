//go:build linux && integration

package devices

import "testing"

// TestLivePingLoopback exercises the real ICMPv6 raw-socket pinger against the
// loopback address. Needs CAP_NET_RAW (privileged container).
func TestLivePingLoopback(t *testing.T) {
	online, latency := pingICMPv6("::1")
	if !online {
		t.Fatal("ping ::1 should succeed with a raw ICMPv6 socket")
	}
	if latency == nil {
		t.Error("a successful ping should report a latency")
	}
}

// TestLivePingUnreachable confirms an unreachable address reports offline
// (not a hang or panic) within the read deadline.
func TestLivePingUnreachable(t *testing.T) {
	// 0100:: is reserved/discard — no reply expected.
	online, _ := pingICMPv6("0100::1")
	if online {
		t.Error("discard-prefix address should report offline")
	}
}
