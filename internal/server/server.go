package server

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/yggnode"
)

// Server wires together all HTTP handlers and holds shared dependencies.
type Server struct {
	cfg      config.Config
	node     yggnode.Node
	embedded bool // true when node is backed by an in-process core (EMBEDDED_YGG)
	mux      *http.ServeMux
	handler  http.Handler // mux wrapped with CORS middleware
	http     *http.Server // set by ListenAndServe; used by Shutdown
}

// New builds a Server. By default the mesh node is reached over the Yggdrasil
// admin socket (cfg.YggdrasilSocket), matching the daemon+socket architecture.
// When cfg.EmbeddedYgg is set, the Yggdrasil core runs in-process instead: New
// loads cfg.YggdrasilConfig (preserving its on-disk PrivateKey), constructs the
// core, and brings up its kernel TUN and multicast discovery — mirroring what
// the separate daemon would do on boot. An error here (e.g. a malformed config,
// or TUN setup failing without NET_ADMIN) is fatal: a half-started embedded node
// would silently break the firewall/exit-node/device paths that depend on a
// real interface, so it's surfaced rather than continuing degraded.
func New(cfg config.Config) (*Server, error) {
	node, embedded, err := buildNode(cfg)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:      cfg,
		node:     node,
		embedded: embedded,
		mux:      http.NewServeMux(),
	}
	s.routes()
	s.handler = corsMiddleware(cfg.CORSOrigins, s.mux)
	return s, nil
}

func buildNode(cfg config.Config) (yggnode.Node, bool, error) {
	if !cfg.EmbeddedYgg {
		return yggnode.NewSocketNode(cfg.YggdrasilSocket), false, nil
	}
	node, err := yggnode.NewEmbeddedNode(cfg.YggdrasilConfig, yggnode.NewLogger(os.Stderr))
	if err != nil {
		return nil, false, fmt.Errorf("embedded yggdrasil node: %w", err)
	}
	if err := node.StartTUN(); err != nil {
		node.Close()
		return nil, false, fmt.Errorf("embedded yggdrasil node: %w", err)
	}
	// internal/firewall and internal/exitnode learn which interface to operate
	// on from YGGDRASIL_IFNAME, independently of this node's own config — keep
	// them pointed at whatever interface StartTUN actually created (resolving
	// "auto"/config drift) rather than silently defaulting to "ygg0" when the
	// real interface has a different name. A "none"/"dummy" config (no kernel
	// interface at all) leaves the env var untouched — there's nothing real for
	// those packages to target either way.
	if realIfName := node.TUNName(); realIfName != "" {
		os.Setenv("YGGDRASIL_IFNAME", realIfName)
	}
	if err := node.StartMulticast(); err != nil {
		node.Close()
		return nil, false, fmt.Errorf("embedded yggdrasil node: %w", err)
	}
	return node, true, nil
}

// Close releases the node's resources (goroutines, and — in embedded mode —
// the kernel TUN and multicast listeners). The socket-backed node has nothing
// to release. Safe to call on a Server whose New() call failed partway (New
// itself already tears down a partially-started embedded node on error).
func (s *Server) Close() error {
	if c, ok := s.node.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// Shutdown gracefully stops the HTTP listener (if ListenAndServe is running)
// and then releases the node via Close, so an embedded node's kernel TUN and
// multicast listeners are torn down cleanly on process exit rather than only
// on OS reclaim. Safe to call even if ListenAndServe was never started.
func (s *Server) Shutdown(ctx context.Context) error {
	var err error
	if s.http != nil {
		err = s.http.Shutdown(ctx)
	}
	if cerr := s.Close(); cerr != nil && err == nil {
		err = cerr
	}
	return err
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

// ListenAndServe blocks serving HTTP until Shutdown is called (from another
// goroutine, typically on a signal) or a fatal listener error occurs; a clean
// Shutdown-triggered stop returns nil (mirroring http.Server.Shutdown's own
// http.ErrServerClosed-suppression contract).
func (s *Server) ListenAndServe() error {
	log.Printf("ratatoskrd listening on %s", s.cfg.ListenAddr)
	s.http = &http.Server{Addr: s.cfg.ListenAddr, Handler: s}
	if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
