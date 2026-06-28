package server

import "net/http"

// handlePeers mirrors the Python /api/peers (GET): it queries getPeers over the
// admin socket and returns {"peers": [...]} with each peer mapped through
// normalizePeer. Defaults to an empty list when the reply carries no peers
// field (Python's result.get('peers', [])).
func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	result, err := s.ygg.Send("getPeers", nil)
	if err != nil {
		writeYggError(w, err)
		return
	}

	raw, _ := result["peers"].([]any)
	peers := make([]any, 0, len(raw))
	for _, p := range raw {
		m, _ := p.(map[string]any)
		peers = append(peers, normalizePeer(m))
	}

	writeJSON(w, http.StatusOK, map[string]any{"peers": peers})
}

// normalizePeer maps raw admin-socket peer fields onto the shape the frontend
// expects, mirroring the Python backend's normalize_peer(). It tolerates the
// alternate field names different Yggdrasil versions emit (remote/ip,
// tx_bytes, bytes_recvd/rx_bytes). A nil map yields all defaults.
func normalizePeer(p map[string]any) map[string]any {
	return map[string]any{
		"uri":        pick(p, "", "uri", "remote"),
		"address":    pick(p, "", "address", "ip"),
		"key":        pick(p, "", "key"),
		"port":       pick(p, 0, "port"),
		"priority":   pick(p, 0, "priority"),
		"cost":       pick(p, 0, "cost"),
		"up":         pick(p, false, "up"),
		"inbound":    pick(p, false, "inbound"),
		"uptime":     pick(p, 0, "uptime"),
		"bytes_sent": pick(p, 0, "bytes_sent", "tx_bytes"),
		"bytes_recv": pick(p, 0, "bytes_recvd", "bytes_recv", "rx_bytes"),
		"latency_ms": pick(p, 0, "latency_ms"),
	}
}
