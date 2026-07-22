package server

import (
	"net/http"
	"strings"
)

// corsMiddleware sets CORS headers on /api/* responses and answers preflight
// OPTIONS requests, so a browser tab loaded from one node's origin can drive a
// different node's API (the "Connect to a node" remote-control flow).
//
// Auth here is a bearer token in the Authorization header, never cookies, so
// there are no ambient credentials and CSRF does not apply *for token-gated
// routes* — a wildcard origin can't read another origin's token. But that
// reasoning doesn't cover routes with no auth at all, so wildcard is opt-in,
// not the default: an empty RATATOSKR_CORS_ORIGINS means same-origin only
// (cross-origin requests get no Access-Control-Allow-Origin and fail closed).
// Set RATATOSKR_CORS_ORIGINS=* to enable the cross-origin remote-control flow,
// or a comma-separated allowlist for a specific set of origins. Static asset
// paths are left untouched.
func corsMiddleware(origins string, next http.Handler) http.Handler {
	allowAll := origins == "*"
	allowed := map[string]bool{}
	if !allowAll {
		for _, o := range strings.Split(origins, ",") {
			if o = strings.TrimSpace(o); o != "" {
				allowed[o] = true
			}
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" {
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if allowed[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
		}
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
