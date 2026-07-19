package server

import (
	"encoding/json"
	"net/http"
	"os"
)

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	// In embedded mode there is no admin-socket file to stat — the node is
	// this process — so it's always considered "present"; responsiveness is
	// still determined by an actual Self() call below either way.
	socketExists := s.embedded
	if !socketExists {
		if _, err := os.Stat(s.cfg.YggdrasilSocket); err == nil {
			socketExists = true
		}
	}

	socketResponsive := false
	if socketExists {
		_, err := s.node.Self()
		socketResponsive = err == nil
	}

	status := "connected"
	if !socketResponsive {
		status = "disconnected"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":            "ok",
		"yggdrasil_socket":  status,
		"socket_path":       s.cfg.YggdrasilSocket,
		"socket_exists":     socketExists,
		"socket_responsive": socketResponsive,
		"backend_version":   s.cfg.BackendVersion,
	})
}
