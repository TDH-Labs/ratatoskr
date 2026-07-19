package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/tdhlabs/ratatoskr/internal/ipv4block"
	"github.com/tdhlabs/ratatoskr/internal/yggconf"
)

// peerURIFromBody extracts and trims the "uri" field from a JSON request body,
// tolerating absent/garbage bodies (Python: request.get_json(silent=True) or {}).
func peerURIFromBody(r *http.Request) string {
	var body struct {
		URI string `json:"uri"`
	}
	json.NewDecoder(r.Body).Decode(&body) // ignore errors → empty uri → 400
	return strings.TrimSpace(body.URI)
}

// handleAddPeer mirrors the Python /api/peers POST: add a peer at runtime over
// the admin socket, then persist it to config. The socket change is
// authoritative; persistence is best-effort and reported in "persisted".
func (s *Server) handleAddPeer(w http.ResponseWriter, r *http.Request) {
	uri := peerURIFromBody(r)
	if uri == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": `Missing "uri"`})
		return
	}
	if _, err := s.ygg.Send("addPeer", map[string]any{"uri": uri}); err != nil {
		writeYggError(w, err)
		return
	}
	persisted := yggconf.PersistPeer(s.cfg.YggdrasilConfig, uri, true)
	s.refreshIPv4Allowlist()
	writeJSON(w, http.StatusOK, map[string]any{"status": "peer_added", "uri": uri, "persisted": persisted})
}

// handleRemovePeer mirrors the Python /api/peers DELETE: remove a peer at
// runtime over the admin socket, then drop it from config.
func (s *Server) handleRemovePeer(w http.ResponseWriter, r *http.Request) {
	uri := peerURIFromBody(r)
	if uri == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": `Missing "uri"`})
		return
	}
	if _, err := s.ygg.Send("removePeer", map[string]any{"uri": uri}); err != nil {
		writeYggError(w, err)
		return
	}
	persisted := yggconf.PersistPeer(s.cfg.YggdrasilConfig, uri, false)
	s.refreshIPv4Allowlist()
	writeJSON(w, http.StatusOK, map[string]any{"status": "peer_removed", "uri": uri, "persisted": persisted})
}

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

// refreshIPv4Allowlist re-fetches the current peer list and re-applies the
// IPv4 kill switch's allow-list to match, so a peer added/removed after the
// kill switch armed doesn't get left out (or left stale). Best-effort — a
// failure here doesn't fail the add/remove request itself, matching the
// existing "persisted" best-effort convention for yggconf.PersistPeer above.
// ipv4block.RefreshClientAllowlist is itself a no-op if the kill switch isn't
// currently active, so this is cheap to call unconditionally.
func (s *Server) refreshIPv4Allowlist() {
	raw, err := s.ygg.Send("getPeers", nil)
	if err != nil {
		return
	}
	peers, _ := ipv4block.ExtractPeerIPv4s(raw)
	ipv4block.RefreshClientAllowlist(s.cfg.StateFile, peers)
}
