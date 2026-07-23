package server

import "net/http"

// securityHeadersMiddleware sets baseline response headers on every request
// (API and static alike) — this backend also serves the frontend's static
// export, and next.config.js can't set them itself under `output: 'export'`
// (Next's headers() config isn't honored in static-export mode), so they
// have to come from here.
//
// script-src carries 'unsafe-inline': the static export's React Server
// Components hydration payload ships as inline `self.__next_f.push(...)`
// script blocks (verified against the actual built output, frontend/out) —
// blocking inline scripts entirely would break hydration on every page, not
// just close a defense-in-depth gap. This is a real, disclosed trade-off:
// it does not stop inline-script-injection XSS, but 'self' still blocks
// loading a script from any attacker-controlled external origin, and
// frame-ancestors/X-Frame-Options fully stop framing regardless. Verified
// no inline <style> blocks or style="" attributes are used, so style-src
// doesn't need the same relaxation.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// img-src adds data: because QR codes (peering invites, admin-device
		// pairing) render as inline data: URIs — under a bare default-src
		// 'self' the browser would refuse to load them, so the policy has to
		// say so explicitly rather than silently breaking that UI.
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
