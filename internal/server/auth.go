package server

import (
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/tdhlabs/ratatoskr/internal/admins"
	"github.com/tdhlabs/ratatoskr/internal/devices"
)

// remoteIP extracts the caller's IP from RemoteAddr (host:port or [ipv6]:port).
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func isLoopback(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.IsLoopback()
}

// isLoopbackHost reports whether a URL hostname refers to this machine, by
// literal address or by the reserved "localhost" name.
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	return isLoopback(host)
}

func bearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

// localOnly restricts an endpoint to loopback callers. Management of the trust
// anchor (key export/import, admin enrollment) is done by the operator from the
// device itself, so it is never reachable off loopback.
func (s *Server) localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(remoteIP(r)) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "This action can only be performed locally"})
			return
		}
		next(w, r)
	}
}

// requireAdmin gates an operational endpoint: allowed if the caller is loopback,
// OR is on the Yggdrasil mesh (0200::/7) AND presents a valid bearer token bound
// to that mesh address. Any other caller is refused — exposing the port off-mesh
// never exposes management.
func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		addr := remoteIP(r)
		if isLoopback(addr) {
			next(w, r)
			return
		}
		if !devices.IsYggAddress(addr) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "This action requires local or mesh-admin access"})
			return
		}
		rec := admins.Verify(s.cfg.AdminsStateFile, bearerToken(r), addr)
		if rec == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Admin authentication required"})
			return
		}
		admins.Audit(s.cfg.AuditFile, r.URL.Path, addr, rec["id"])
		next(w, r)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// commanderPort is the management port (used to build node-to-node URLs).
func (s *Server) commanderPort() int {
	return portOf(s.cfg.ListenAddr, 8080)
}

// joinPort is the join-request listener's port. This is the ONLY port the
// membership firewall opens to non-members (see firewall.BuildRuleSet).
func (s *Server) joinPort() int {
	return portOf(s.cfg.JoinListenAddr, 8081)
}

func portOf(addr string, def int) int {
	_, port, err := net.SplitHostPort(addr)
	if err == nil {
		if p, err := strconv.Atoi(port); err == nil {
			return p
		}
	}
	return def
}

// selfIdentity returns this node's (ygg address, node key) from the admin socket.
func (s *Server) selfIdentity() (string, string, error) {
	result, err := s.ygg.Send("getSelf", nil)
	if err != nil {
		return "", "", err
	}
	addr, _ := result["address"].(string)
	key, _ := result["key"].(string)
	return addr, key, nil
}
