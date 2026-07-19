package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/exitnode"
	"github.com/tdhlabs/ratatoskr/internal/ipv4block"
	"github.com/tdhlabs/ratatoskr/internal/network"
)

// handleExitNodeStatus reports whether this node is acting as an exit gateway.
func (s *Server) handleExitNodeStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, exitnode.Status(s.cfg.StateFile))
}

// handleExitNodeSet enables/disables this node as an IPv6 exit gateway. When
// membership is enforced, the gateway is scoped to member addresses.
func (s *Server) handleExitNodeSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	var state map[string]any
	var err error
	if body.Enabled {
		var sources []string
		net := network.LoadState(s.cfg.NetworkStateFile)
		if boolVal(net["enforcement"]) {
			sources = network.MemberAddresses(net)
		}
		state, err = exitnode.Enable(s.cfg.StateFile, sources)
	} else {
		state, err = exitnode.Disable(s.cfg.StateFile)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, withStatus("exit_node_updated", state))
}

// handleClientExitStatus reports whether this node routes through a remote exit.
func (s *Server) handleClientExitStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, exitnode.ClientStatus(s.cfg.StateFile))
}

// handleClientExitSet uses or stops using a remote exit node.
func (s *Server) handleClientExitSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool   `json:"enabled"`
		Address string `json:"address"`
		Prefix  string `json:"prefix"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	var state map[string]any
	var err error
	if body.Enabled {
		if body.Address == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": `Missing "address"`})
			return
		}
		prefix := body.Prefix
		if prefix == "" {
			prefix = "::/0"
		}
		// The IPv4 kill switch that arms alongside client-exit must allow-list
		// live peer connections or it would sever this node's own mesh
		// connectivity — fail closed (refuse to enable) rather than arm the
		// switch with an empty allow-list if the current peer list can't be
		// read at all.
		peersRaw, peersErr := s.ygg.Send("getPeers", nil)
		if peersErr != nil {
			writeYggError(w, peersErr)
			return
		}
		peers, _ := ipv4block.ExtractPeerIPv4s(peersRaw)
		state, err = exitnode.UseExitNode(s.cfg.StateFile, body.Address, prefix, peers)
	} else {
		state, err = exitnode.ClearExitNode(s.cfg.StateFile)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, withStatus("client_exit_updated", state))
}

// withStatus returns a copy of state with a "status" field, mirroring the
// Python {'status': '...', **state} spread.
func withStatus(status string, state map[string]any) map[string]any {
	out := map[string]any{"status": status}
	for k, v := range state {
		out[k] = v
	}
	return out
}

func boolVal(v any) bool {
	b, _ := v.(bool)
	return b
}
