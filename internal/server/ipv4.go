package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/exitnode"
	"github.com/tdhlabs/ratatoskr/internal/ipv4block"
)

// currentPeers fetches the live peer list and extracts IPv4 underlay
// addresses for the kill switch's allow-list. Best-effort: on an admin-socket
// error it returns (nil, nil, err) so callers can decide whether to fail
// closed (arming/re-arming the kill switch) or proceed with an empty list
// (a pure status read, where stale/absent peer data is informational only).
func (s *Server) currentPeers() ([]ipv4block.PeerAddr, []string, error) {
	raw, err := s.ygg.Send("getPeers", nil)
	if err != nil {
		return nil, nil, err
	}
	peers, unresolved := ipv4block.ExtractPeerIPv4s(raw)
	return peers, unresolved, nil
}

// handleIPv4PolicyStatus reports the combined gateway + client IPv4-block
// status. Peers are fetched best-effort for the client side's allow-list
// visibility; a fetch error just yields an empty list rather than failing the
// whole status read.
func (s *Server) handleIPv4PolicyStatus(w http.ResponseWriter, r *http.Request) {
	peers, unresolved, _ := s.currentPeers()
	writeJSON(w, http.StatusOK, map[string]any{
		"gateway": ipv4block.GatewayStatus(s.cfg.StateFile),
		"client":  ipv4block.ClientStatus(s.cfg.StateFile, peers, unresolved),
	})
}

// handleIPv4GatewayAuthSet toggles gateway-side IPv4-forwarding authorization.
// If the exit-node gateway is currently enabled, the change is reconciled
// immediately (the block is applied/lifted right away, not on the next
// Enable call).
func (s *Server) handleIPv4GatewayAuthSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Authorized bool `json:"authorized"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	gatewayEnabled := boolVal(exitnode.Status(s.cfg.StateFile)["enabled"])
	state, err := ipv4block.SetGatewayAuthorized(s.cfg.StateFile, body.Authorized, gatewayEnabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, withStatus("ipv4_gateway_policy_updated", state))
}

// handleIPv4ClientAuthSet toggles client-side IPv4 kill-switch authorization.
// If client-exit is currently active, the change is reconciled immediately.
// Fails closed (rather than reconciling with an empty allow-list) if the
// current peer list can't be read AND client-exit is active — the same
// safety reasoning as arming the kill switch in the first place
// (handleClientExitSet): an empty allow-list would cut every peer connection.
func (s *Server) handleIPv4ClientAuthSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Authorized bool `json:"authorized"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	clientActive := boolVal(exitnode.ClientStatus(s.cfg.StateFile)["enabled"])
	peers, unresolved, peersErr := s.currentPeers()
	if peersErr != nil && clientActive {
		writeYggError(w, peersErr)
		return
	}

	state, err := ipv4block.SetClientAuthorized(s.cfg.StateFile, body.Authorized, clientActive, peers, unresolved)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, withStatus("ipv4_client_policy_updated", state))
}
