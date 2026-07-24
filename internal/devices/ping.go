package devices

import (
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv6"
)

// pingICMPv6 sends one ICMPv6 echo to a Yggdrasil address and reports
// reachability + RTT. It opens a raw ICMPv6 socket, so at runtime it needs
// CAP_NET_RAW (the appliance container has it); without privilege or on a
// failure it reports offline rather than erroring. Compiles on all platforms.
func pingICMPv6(address string) (bool, *float64) {
	dst := net.ParseIP(address)
	if dst == nil {
		return false, nil
	}
	conn, err := icmp.ListenPacket("ip6:ipv6-icmp", "::")
	if err != nil {
		return false, nil // no privilege / unsupported
	}
	defer conn.Close()

	echoID, echoSeq := os.Getpid()&0xffff, 1
	msg := icmp.Message{
		Type: ipv6.ICMPTypeEchoRequest, Code: 0,
		Body: &icmp.Echo{ID: echoID, Seq: echoSeq, Data: []byte("ratatoskr")},
	}
	wb, err := msg.Marshal(nil)
	if err != nil {
		return false, nil
	}

	start := time.Now()
	if _, err := conn.WriteTo(wb, &net.IPAddr{IP: dst}); err != nil {
		return false, nil
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))

	rb := make([]byte, 1500)
	for {
		n, peer, err := conn.ReadFrom(rb)
		if err != nil {
			return false, nil // timeout / unreachable
		}
		rm, err := icmp.ParseMessage(ipv6ICMPProto, rb[:n])
		if err != nil {
			continue
		}
		if rm.Type == ipv6.ICMPTypeEchoReply {
			if pa, ok := peer.(*net.IPAddr); ok && !pa.IP.Equal(dst) {
				continue // reply from someone else
			}
			// Match the echo ID/Seq too: this is a shared raw socket, so
			// without it any echo reply from the right peer counts as ours —
			// including one answering a different probe entirely.
			if echo, ok := rm.Body.(*icmp.Echo); !ok || echo.ID != echoID || echo.Seq != echoSeq {
				continue
			}
			ms := float64(time.Since(start).Microseconds()) / 1000.0
			return true, &ms
		}
	}
}

// ipv6ICMPProto is the IANA protocol number for ICMPv6.
const ipv6ICMPProto = 58
