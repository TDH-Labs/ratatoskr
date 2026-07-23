package server

import (
	"log"
	"net/http"
	"time"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// HTTP server timeouts. Bare http.ListenAndServe has none of these, which
// leaves a slow-headers/slow-body connection (slowloris) able to tie up a
// handler goroutine indefinitely. ReadHeaderTimeout bounds how long a client
// gets to finish sending headers; ReadTimeout/WriteTimeout bound the whole
// request/response; IdleTimeout bounds how long a keep-alive connection may
// sit idle between requests.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 120 * time.Second
)

// Server wires together all HTTP handlers and holds shared dependencies.
type Server struct {
	cfg     config.Config
	ygg     *yggadmin.Client
	mux     *http.ServeMux
	handler http.Handler // mux wrapped with CORS middleware

	// joinMux/joinHandler are the second, deliberately tiny listener: it
	// serves ONLY POST /api/network/join-request. See joinRoutes.
	joinMux     *http.ServeMux
	joinHandler http.Handler
}

func New(cfg config.Config) *Server {
	s := &Server{
		cfg:     cfg,
		ygg:     &yggadmin.Client{SocketPath: cfg.YggdrasilSocket},
		mux:     http.NewServeMux(),
		joinMux: http.NewServeMux(),
	}
	s.routes()
	s.joinRoutes()

	var rl *rateLimiter
	if cfg.RateLimitRPS > 0 {
		rl = newRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst)
	}
	// csrf sits inside cors so preflight OPTIONS is still answered by the CORS
	// layer, but outside the mux so every state-changing route — including the
	// loopback-only trust-anchor endpoints — is covered.
	s.handler = securityHeadersMiddleware(
		corsMiddleware(cfg.CORSOrigins,
			csrfMiddleware(
				rateLimitMiddleware(rl,
					bodyLimitMiddleware(cfg.MaxBodyBytes, s.mux)))))

	// The join listener gets the identical middleware chain — it is the one
	// surface reachable by a caller with no credential and no membership, so
	// it needs the body cap, the rate limiter and the CSRF guard at least as
	// much as the management port does. Its own rate limiter instance, so a
	// flood of join attempts can't consume the management port's budget.
	var joinRL *rateLimiter
	if cfg.RateLimitRPS > 0 {
		joinRL = newRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst)
	}
	s.joinHandler = securityHeadersMiddleware(
		corsMiddleware(cfg.CORSOrigins,
			csrfMiddleware(
				rateLimitMiddleware(joinRL,
					bodyLimitMiddleware(cfg.MaxBodyBytes, s.joinMux)))))
	return s
}

// joinRoutes registers the ONLY route served on the join listener.
//
// Everything else stays on the management listener, which the membership
// firewall no longer opens — so under enforcement a non-member can reach this
// one endpoint and nothing else. join-request is also still registered on the
// management mux (see routes) so that loopback callers, and joiners talking to
// an older node that has no second listener, keep working.
func (s *Server) joinRoutes() {
	s.joinMux.HandleFunc("POST /api/network/join-request", s.handleNetworkJoinRequest)
}

func (s *Server) routes() {
	// /api/status stays open as a health check (it discloses only liveness;
	// socket_path is loopback-only, see status.go). /api/self is gated: it
	// returns this node's full public key, subnet and routing entries, which is
	// topology intelligence an anonymous mesh caller shouldn't be handed.
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/self", s.requireAdmin(s.handleSelf))

	// Peer/bootstrap management: all mesh-topology-affecting, admin-gated.
	s.mux.HandleFunc("GET /api/peers", s.requireAdmin(s.handlePeers))
	s.mux.HandleFunc("POST /api/peers", s.requireAdmin(s.handleAddPeer))
	s.mux.HandleFunc("DELETE /api/peers", s.requireAdmin(s.handleRemovePeer))
	s.mux.HandleFunc("POST /api/bootstrap", s.requireAdmin(s.handleBootstrap))

	// Network membership: status + join-request are open/mesh-reachable;
	// create/enforcement require admin; export-key is loopback-only.
	s.mux.HandleFunc("GET /api/network", s.handleNetworkStatus)
	s.mux.HandleFunc("POST /api/network/create", s.requireAdmin(s.handleNetworkCreate))
	s.mux.HandleFunc("POST /api/network/enforcement", s.requireAdmin(s.handleNetworkEnforcement))
	s.mux.HandleFunc("POST /api/network/join-request", s.handleNetworkJoinRequest)
	s.mux.HandleFunc("POST /api/network/export-key", s.localOnly(s.handleNetworkExportKey))

	s.mux.HandleFunc("GET /api/network/invite", s.requireAdmin(s.handleNetworkInvite))
	s.mux.HandleFunc("POST /api/network/join", s.requireAdmin(s.handleNetworkJoin))
	s.mux.HandleFunc("GET /api/network/roster", s.handleNetworkRoster)
	s.mux.HandleFunc("POST /api/network/approve", s.requireAdmin(s.handleNetworkApprove))
	s.mux.HandleFunc("POST /api/network/deny", s.requireAdmin(s.handleNetworkDeny))
	s.mux.HandleFunc("POST /api/network/revoke", s.requireAdmin(s.handleNetworkRevoke))
	s.mux.HandleFunc("POST /api/network/sync", s.requireAdmin(s.handleNetworkSync))
	s.mux.HandleFunc("POST /api/network/private-mode", s.requireAdmin(s.handleNetworkPrivateMode))
	s.mux.HandleFunc("POST /api/network/import-key", s.localOnly(s.handleNetworkImportKey))
	s.mux.HandleFunc("POST /api/network/leave", s.requireAdmin(s.handleNetworkLeave))

	// Remote-admin devices: enrollment/listing/revocation are loopback-only.
	s.mux.HandleFunc("GET /api/admin/devices", s.localOnly(s.handleAdminList))
	s.mux.HandleFunc("POST /api/admin/devices", s.localOnly(s.handleAdminAdd))
	s.mux.HandleFunc("DELETE /api/admin/devices/{id}", s.localOnly(s.handleAdminRevoke))

	// Peering invite: unauthenticated by design (this is the QR/link a new
	// device scans to learn how to peer in, before it has any credential).
	// Generating an invite is an owner action, and the payload discloses this
	// node's real public underlay IP (and triggers an outbound lookup to get
	// it), so it must not be readable by any anonymous mesh caller.
	s.mux.HandleFunc("GET /api/invite", s.requireAdmin(s.handleInvite))

	// Exit-node gateway, device book, client-exit routing: all admin-gated —
	// each mutates routing/forwarding state or discloses topology.
	s.mux.HandleFunc("GET /api/exit-node", s.requireAdmin(s.handleExitNodeStatus))
	s.mux.HandleFunc("POST /api/exit-node", s.requireAdmin(s.handleExitNodeSet))
	s.mux.HandleFunc("GET /api/client-exit", s.requireAdmin(s.handleClientExitStatus))
	s.mux.HandleFunc("POST /api/client-exit", s.requireAdmin(s.handleClientExitSet))
	s.mux.HandleFunc("GET /api/devices", s.requireAdmin(s.handleDevicesList))
	s.mux.HandleFunc("POST /api/devices", s.requireAdmin(s.handleDevicesAdd))
	s.mux.HandleFunc("PUT /api/devices", s.requireAdmin(s.handleDevicesUpdate))
	s.mux.HandleFunc("DELETE /api/devices", s.requireAdmin(s.handleDevicesRemove))
	s.mux.HandleFunc("GET /api/devices/hosts", s.requireAdmin(s.handleDevicesHosts))

	// All non-/api paths are served from the static frontend build.
	s.mux.Handle("/", s.staticHandler())
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// JoinHandler exposes the join-request listener's handler, so a test can assert
// exactly what that mesh-reachable surface serves without binding a port.
func (s *Server) JoinHandler() http.Handler { return s.joinHandler }

func (s *Server) ListenAndServe() error {
	log.Printf("ratatoskrd listening on %s", s.cfg.ListenAddr)
	srv := &http.Server{
		Addr:              s.cfg.ListenAddr,
		Handler:           s,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
	return srv.ListenAndServe()
}

// ListenAndServeJoin serves the join-request-only listener. Same timeouts as
// the management listener; it is mesh-reachable and unauthenticated, so the
// slowloris bounds matter here at least as much.
func (s *Server) ListenAndServeJoin() error {
	log.Printf("ratatoskrd join listener on %s (join-request only)", s.cfg.JoinListenAddr)
	srv := &http.Server{
		Addr:              s.cfg.JoinListenAddr,
		Handler:           s.joinHandler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
	return srv.ListenAndServe()
}
