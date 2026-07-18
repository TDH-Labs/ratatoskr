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
// there are no ambient credentials and CSRF does not apply — a wildcard origin
// is safe because a third-party site still cannot read another origin's token.
// Origins can be locked down with RATATOSKR_CORS_ORIGINS (comma-separated) for
// defence in depth. Static asset paths are left untouched.
func corsMiddleware(origins string, next http.Handler) http.Handler {
	allowAll := origins == "" || origins == "*"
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
