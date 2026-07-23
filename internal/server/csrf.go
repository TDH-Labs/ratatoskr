package server

import (
	"mime"
	"net/http"
	"strings"
)

// safeMethod reports whether a method is read-only and therefore not a CSRF
// concern (it changes no state, and CORS still governs reading the response).
func safeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

// csrfMiddleware protects the *loopback-trusted* control path from a browser
// being used as a confused deputy.
//
// requireAdmin/localOnly deliberately treat a loopback caller as authorized
// with no token ("you are already at the machine"). A browser breaks that
// assumption: any page the operator visits can issue a cross-origin request to
// http://127.0.0.1:8080, and the *request* is delivered even when CORS forbids
// reading the *response* — so for a state-changing endpoint the side effect has
// already landed by the time CORS intervenes. Same-origin CORS alone does not
// close this.
//
// Two checks, in order of strength:
//
//  1. Content-Type must be application/json on every state-changing request.
//     This is the control that actually closes the hole: text/plain,
//     application/x-www-form-urlencoded and multipart/form-data are
//     CORS-safelisted and can be sent cross-origin with NO preflight, which is
//     exactly how a hostile page would reach a loopback-trusted endpoint.
//     Requiring application/json forces a preflight, which the (same-origin by
//     default) CORS layer then refuses. Non-browser clients are unaffected —
//     they simply send the header, as the frontend and the node-to-node
//     join-request POST already do.
//
//  2. Sec-Fetch-Site must not be cross-site/same-site, for requests that carry
//     no bearer token. This is defense-in-depth for browsers that send the
//     header. Token-bearing requests are exempt because a bearer token is a
//     non-ambient credential — a cross-site attacker can neither read nor forge
//     one — and exempting them keeps the opt-in cross-origin remote-control
//     flow (RATATOSKR_CORS_ORIGINS=*) working.
func csrfMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || safeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}

		if bearerToken(r) == "" {
			switch r.Header.Get("Sec-Fetch-Site") {
			case "cross-site", "same-site":
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "Cross-site requests may not change state on this node",
				})
				return
			}
		}

		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{
				"error": `Content-Type must be "application/json"`,
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}
