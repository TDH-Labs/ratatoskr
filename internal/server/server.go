package server

import (
	"log"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// Server wires together all HTTP handlers and holds shared dependencies.
type Server struct {
	cfg config.Config
	ygg *yggadmin.Client
	mux *http.ServeMux
}

func New(cfg config.Config) *Server {
	s := &Server{
		cfg: cfg,
		ygg: &yggadmin.Client{SocketPath: cfg.YggdrasilSocket},
		mux: http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/self", s.handleSelf)
	s.mux.HandleFunc("GET /api/peers", s.handlePeers)
	s.mux.HandleFunc("POST /api/peers", s.handleAddPeer)
	s.mux.HandleFunc("DELETE /api/peers", s.handleRemovePeer)
	s.mux.HandleFunc("POST /api/bootstrap", s.handleBootstrap)

	// All non-/api paths are served from the static frontend build.
	s.mux.Handle("/", s.staticHandler())
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) ListenAndServe() error {
	log.Printf("ratatoskrd listening on %s", s.cfg.ListenAddr)
	return http.ListenAndServe(s.cfg.ListenAddr, s)
}
