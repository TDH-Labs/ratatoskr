package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/firewall"
	"github.com/tdhlabs/ratatoskr/internal/network"
)

// netError maps a network.NetworkError to a 400, anything else to 500.
func netError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
}

// handleNetworkStatus returns membership status plus live firewall state. Open.
func (s *Server) handleNetworkStatus(w http.ResponseWriter, r *http.Request) {
	status := network.PublicStatus(network.LoadState(s.cfg.NetworkStateFile))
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
	res, err := network.AddJoinRequest(s.cfg.NetworkStateFile, name, body.Address, body.NodeKey)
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

	state := network.LoadState(s.cfg.NetworkStateFile)
	if network.PublicStatus(state)["role"] == network.RoleNone {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Join or create a network first"})
		return
	}
	state["enforcement"] = body.Enabled
	if err := network.SaveState(s.cfg.NetworkStateFile, state); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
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

// handleNetworkExportKey returns the network private key. localOnly.
func (s *Server) handleNetworkExportKey(w http.ResponseWriter, r *http.Request) {
	exported, err := network.ExportKey(s.cfg.NetworkStateFile)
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
	return firewall.Apply(members, s.commanderPort())
}
