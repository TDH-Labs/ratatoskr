package server

import "net/http"

// bodyLimitMiddleware caps every inbound request body at maxBytes via
// http.MaxBytesReader, so a handler's json.Decode can't be made to buffer an
// arbitrarily large body (a request that exceeds the cap fails with an error
// from Decode/Read, which existing handlers already treat as a 400 or a no-op
// "empty" body — no handler special-casing needed). maxBytes <= 0 disables
// the cap.
func bodyLimitMiddleware(maxBytes int64, next http.Handler) http.Handler {
	if maxBytes <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		next.ServeHTTP(w, r)
	})
}
