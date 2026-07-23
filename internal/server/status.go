package server

import (
	"encoding/json"
	"net/http"
	"os"
)

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	socketExists := false
	if _, err := os.Stat(s.cfg.YggdrasilSocket); err == nil {
		socketExists = true
	}

	socketResponsive := false
	if socketExists {
		_, err := s.ygg.Send("getSelf", nil)
		socketResponsive = err == nil
	}

	status := "connected"
	if !socketResponsive {
		status = "disconnected"
	}

	body := map[string]any{
		"status":            "ok",
		"yggdrasil_socket":  status,
		"socket_exists":     socketExists,
		"socket_responsive": socketResponsive,
		"backend_version":   s.cfg.BackendVersion,
	}
	// socket_path describes the host filesystem layout, which an anonymous
	// caller on the mesh has no business learning. It stays for the local
	// operator, where it's a genuinely useful troubleshooting field.
	if isLoopback(remoteIP(r)) {
		body["socket_path"] = s.cfg.YggdrasilSocket
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}
