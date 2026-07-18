package server

import (
	"encoding/json"
	"errors"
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
func writeYggError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var ce *yggadmin.ConnError
	if errors.As(err, &ce) {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
