package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// writeJSON writes body as a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// pick returns m[k] for the first key k that is present, otherwise def. It
// mirrors the Python backend's chained dict.get(a, dict.get(b, default))
// fallback used for node and peer fields.
func pick(m map[string]any, def any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return def
}

// writeYggError maps a yggadmin error onto the Python backend's status codes:
// a connection failure (ConnError) becomes 503 Service Unavailable, mirroring
// Python's ConnectionError; any other failure becomes 502 Bad Gateway,
// mirroring Python's ValueError. The body is always {"error": "..."}.
//
// The underlying error text can carry internals (notably the admin socket's
// filesystem path), so it is returned verbatim only to a loopback caller — the
// local operator, for whom it's the useful part. Everyone else gets a generic
// message and the detail goes to the server log.
func writeYggError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusBadGateway
	var ce *yggadmin.ConnError
	if errors.As(err, &ce) {
		status = http.StatusServiceUnavailable
	}
	if isLoopback(remoteIP(r)) {
		writeJSON(w, status, map[string]any{"error": err.Error()})
		return
	}
	log.Printf("yggdrasil admin error on %s: %v", r.URL.Path, err)
	writeJSON(w, status, map[string]any{"error": "Could not reach the Yggdrasil node"})
}
