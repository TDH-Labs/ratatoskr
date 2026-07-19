package server

import (
	"log"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// Server wires together all HTTP handlers and holds shared dependencies.
type Server struct {
	cfg     config.Config
	ygg     *yggadmin.Client
	mux     *http.ServeMux
	handler http.Handler // mux wrapped with CORS middleware
}

func New(cfg config.Config) *Server {
	s := &Server{
		cfg: cfg,
		ygg: &yggadmin.Client{SocketPath: cfg.YggdrasilSocket},
		mux: http.NewServeMux(),
	}
	s.routes()
	s.handler = corsMiddleware(cfg.CORSOrigins, s.mux)
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/self", s.handleSelf)
	s.mux.HandleFunc("GET /api/peers", s.handlePeers)
	s.mux.HandleFunc("POST /api/peers", s.handleAddPeer)
	s.mux.HandleFunc("DELETE /api/peers", s.handleRemovePeer)
	s.mux.HandleFunc("POST /api/bootstrap", s.handleBootstrap)

	// Network membership: status + join-request are open/mesh-reachable;
	// create/enforcement require admin; export-key is loopback-only.
	s.mux.HandleFunc("GET /api/network", s.handleNetworkStatus)
	s.mux.HandleFunc("POST /api/network/create", s.requireAdmin(s.handleNetworkCreate))
	s.mux.HandleFunc("POST /api/network/enforcement", s.requireAdmin(s.handleNetworkEnforcement))
	s.mux.HandleFunc("POST /api/network/join-request", s.handleNetworkJoinRequest)
	s.mux.HandleFunc("GET /api/network/export-key", s.localOnly(s.handleNetworkExportKey))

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

	// Peering invite, exit-node gateway, device book, client-exit routing.
	s.mux.HandleFunc("GET /api/invite", s.handleInvite)
	s.mux.HandleFunc("GET /api/exit-node", s.handleExitNodeStatus)
	s.mux.HandleFunc("POST /api/exit-node", s.handleExitNodeSet)
	s.mux.HandleFunc("GET /api/client-exit", s.handleClientExitStatus)
	s.mux.HandleFunc("POST /api/client-exit", s.handleClientExitSet)

	// IPv4 blocking (gateway defensive block + client kill switch): a
	// security-posture toggle, so gated requireAdmin — unlike exit-node/
	// client-exit above, which currently have no gating wrapper at all.
	s.mux.HandleFunc("GET /api/ipv4-policy", s.requireAdmin(s.handleIPv4PolicyStatus))
	s.mux.HandleFunc("POST /api/ipv4-policy/gateway", s.requireAdmin(s.handleIPv4GatewayAuthSet))
	s.mux.HandleFunc("POST /api/ipv4-policy/client", s.requireAdmin(s.handleIPv4ClientAuthSet))
	s.mux.HandleFunc("GET /api/devices", s.handleDevicesList)
	s.mux.HandleFunc("POST /api/devices", s.handleDevicesAdd)
	s.mux.HandleFunc("PUT /api/devices", s.handleDevicesUpdate)
	s.mux.HandleFunc("DELETE /api/devices", s.handleDevicesRemove)
	s.mux.HandleFunc("GET /api/devices/hosts", s.handleDevicesHosts)

	// All non-/api paths are served from the static frontend build.
	s.mux.Handle("/", s.staticHandler())
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) ListenAndServe() error {
	log.Printf("ratatoskrd listening on %s", s.cfg.ListenAddr)
	return http.ListenAndServe(s.cfg.ListenAddr, s)
}
