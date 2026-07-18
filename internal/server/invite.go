package server

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// qrDataURI renders data as a PNG QR code and returns it as a base64 data URI,
// or "" on failure.
func qrDataURI(data string) string {
	png, err := qrcode.Encode(data, qrcode.Low, 256)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

// detectPublicAddress determines this node's publicly reachable address for
// peering invites: explicit PUBLIC_ADDRESS, else a runtime public-IP lookup,
// else none. Never hardcoded. Returns (address, source).
func (s *Server) detectPublicAddress() (string, string) {
	if s.cfg.PublicAddress != "" {
		return s.cfg.PublicAddress, "configured"
	}
	client := &http.Client{Timeout: 5 * time.Second}
	for _, url := range []string{"https://api.ipify.org", "https://ifconfig.me/ip"} {
		resp, err := client.Get(url)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if err != nil {
			continue
		}
		if ip := strings.TrimSpace(string(body)); ip != "" {
			return ip, "auto-detected"
		}
	}
	return "", "unknown"
}

// peeringInfo computes this node's peering string (tls://host:port) for others
// to dial, from its detected public address, plus the raw host and a human
// note when the address is auto-detected or unknown. Shared by handleInvite
// and the combined network invite (handleNetworkInvite).
func (s *Server) peeringInfo() (peering, host, source string, note any) {
	host, source = s.detectPublicAddress()
	if host != "" {
		hostpart := host
		if strings.Contains(host, ":") {
			hostpart = "[" + host + "]"
		}
		peering = "tls://" + hostpart + ":" + s.cfg.PeerListenPort
		if source == "auto-detected" {
			note = "Public address auto-detected. If this node is behind NAT, forward the peering port or set PUBLIC_ADDRESS."
		}
	} else {
		peering = "tls://YOUR.PUBLIC.ADDRESS:" + s.cfg.PeerListenPort
		note = "Could not determine a public address. Replace the host with your node's reachable IP/hostname, or set the PUBLIC_ADDRESS env var."
	}
	return peering, host, source, note
}

// handleInvite generates a peering invite (QR + URI) pointing at this node's
// public underlay address and inbound port.
func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	yggAddress := ""
	if addr, _, err := s.selfIdentity(); err == nil {
		yggAddress = addr // overlay address is informational only
	}

	peering, host, source, note := s.peeringInfo()

	writeJSON(w, http.StatusOK, map[string]any{
		"qr_code":        qrDataURI(peering),
		"peering_string": peering,
		"address":        host,
		"ygg_address":    yggAddress,
		"source":         source,
		"note":           note,
	})
}
