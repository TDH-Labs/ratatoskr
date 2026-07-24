package server

import "net/http"

// handleSelf mirrors the Python /api/self: it queries getSelf over the admin
// socket and returns this node's identity and build info. Missing string fields
// default to "" and missing counters to 0, matching the Python result.get(...)
// shape.
func (s *Server) handleSelf(w http.ResponseWriter, r *http.Request) {
	result, err := s.ygg.Send("getSelf", nil)
	if err != nil {
		writeYggError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"address":         pick(result, "", "address"),
		"key":             pick(result, "", "key"),
		"subnet":          pick(result, "", "subnet"),
		"routing_entries": pick(result, 0, "routing_entries"),
		"build_name":      pick(result, "", "build_name"),
		"build_version":   pick(result, "", "build_version"),
	})
}
