package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/devices"
	"github.com/tdhlabs/ratatoskr/internal/firewall"
	"github.com/tdhlabs/ratatoskr/internal/network"
)

// netError maps a network.NetworkError to a 400, anything else to 500.
func netError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
}

// handleNetworkStatus returns membership status plus live firewall state.
//
// Reachable by anyone (the UI needs it before the node belongs to a network, so
// it can't be admin-gated), but the *membership detail* is gated on the same
// condition as GET /api/network/roster: loopback, or a caller whose mesh source
// address is already a roster member. Without that, this endpoint handed the
// full device inventory of a "private" network — every member's name,
// ygg_address and node_key — to any anonymous caller on the public mesh, which
// silently defeated the roster endpoint's gate.
func (s *Server) handleNetworkStatus(w http.ResponseWriter, r *http.Request) {
	state := network.LoadState(s.cfg.NetworkStateFile)
	status := network.PublicStatus(state)
	if !isLoopback(remoteIP(r)) && !isMemberAddress(state, remoteIP(r)) {
		// Leave the non-sensitive shape intact (role/member_count/enforcement/
		// fingerprint) so the UI and join flow still work for a stranger.
		delete(status, "members")
		delete(status, "pending")
		delete(status, "owner_address")
	}
	status["firewall"] = firewall.Status()
	writeJSON(w, http.StatusOK, status)
}

// handleNetworkCreate creates a new network and becomes its owner. requireAdmin.
func (s *Server) handleNetworkCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	name := body.Name
	if name == "" {
		name = "owner"
	}
	address, key, err := s.selfIdentity()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Could not read node identity: " + err.Error()})
		return
	}
	if _, err := network.CreateNetwork(s.cfg.NetworkStateFile, name, address, key); err != nil {
		netError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, network.PublicStatus(network.LoadState(s.cfg.NetworkStateFile)))
}

// handleNetworkJoinRequest is mesh-reachable: the owner queues a join request. Open.
func (s *Server) handleNetworkJoinRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Address string `json:"ygg_address"`
		NodeKey string `json:"node_key"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	name := body.Name
	if name == "" {
		name = "device"
	}

	// The claimed identity was taken entirely on trust, and ygg_address flows
	// through Approve into MemberAddresses -> nftables rules. Two checks:
	//
	//  - the address must be a well-formed mesh address, so a malformed entry
	//    can never reach the firewall builder; and
	//  - for an on-mesh caller it must be *their own* source address. Yggdrasil
	//    addresses are self-certifying and unspoofable over an established
	//    connection, so this turns a self-asserted claim into an authenticated
	//    one, and incidentally bounds the queue: one identity can hold one slot
	//    (AddJoinRequest also dedups on address now), instead of filling all 50
	//    by rotating node_key.
	//
	// Loopback is exempt: that's the operator enqueuing on the node itself.
	if !devices.IsYggAddress(body.Address) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "ygg_address must be a valid Yggdrasil address (0200::/7)",
		})
		return
	}
	if src := remoteIP(r); !isLoopback(src) && devices.NormalizeAddress(body.Address) != devices.NormalizeAddress(src) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "ygg_address must match the address this request came from",
		})
		return
	}
	if len(body.NodeKey) == 0 || len(body.NodeKey) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "node_key is required"})
		return
	}

	res, err := network.AddJoinRequest(s.cfg.NetworkStateFile, name, devices.NormalizeAddress(body.Address), body.NodeKey)
	if err != nil {
		netError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleNetworkEnforcement toggles the membership firewall. requireAdmin.
func (s *Server) handleNetworkEnforcement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	state, err := network.SetEnforcement(s.cfg.NetworkStateFile, body.Enabled)
	if err != nil {
		netError(w, err)
		return
	}
	var ferr error
	if body.Enabled {
		ferr = s.reapplyEnforcement(state)
	} else {
		ferr = firewall.Clear()
	}
	if ferr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": ferr.Error()})
		return
	}
	status := network.PublicStatus(network.LoadState(s.cfg.NetworkStateFile))
	status["firewall"] = firewall.Status()
	writeJSON(w, http.StatusOK, status)
}

// handleNetworkExportKey returns the network private key, encrypted under a
// caller-supplied passphrase. localOnly. POST (not GET) since it now needs a
// JSON body to carry the passphrase.
func (s *Server) handleNetworkExportKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	exported, err := network.ExportKey(s.cfg.NetworkStateFile, body.Passphrase)
	if err != nil {
		netError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exported)
}

// reapplyEnforcement refreshes the membership firewall from current state, but
// only when enforcement is on (mirroring Python). The owner's own address is
// always included so it never locks itself out.
func (s *Server) reapplyEnforcement(state map[string]any) error {
	if !boolVal(state["enforcement"]) {
		return nil
	}
	members := network.MemberAddresses(state)
	if self, ok := state["self"].(map[string]any); ok {
		if addr, _ := self["ygg_address"].(string); addr != "" {
			members = append(members, addr)
		}
	}
	// The join port — NOT the management port. The firewall opens only the
	// listener a non-member legitimately needs; members reach management
	// through their own source-address accept.
	return firewall.Apply(members, s.joinPort())
}
