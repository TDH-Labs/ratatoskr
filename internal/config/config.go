package config

import (
	"os"
	"path/filepath"
)

// Config holds all runtime configuration, populated from environment variables
// with the same names as the Python backend.
type Config struct {
	FrontendBuildDir string
	YggdrasilSocket  string
	YggdrasilConfig  string
	PublicPeersURL   string
	PeerListenPort   string
	PublicAddress    string
	ListenAddr       string
	BackendVersion   string
}

// execDir returns the directory containing the running binary, used to find
// sibling assets (frontend/out) when no override is set.
func execDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func Load() Config {
	frontendDefault := filepath.Join(execDir(), "frontend", "out")

	return Config{
		FrontendBuildDir: envOr("FRONTEND_BUILD_DIR", frontendDefault),
		YggdrasilSocket:  envOr("YGGDRASIL_SOCKET", "/var/run/yggdrasil/yggdrasil.sock"),
		YggdrasilConfig:  envOr("YGGDRASIL_CONFIG", "/etc/yggdrasil/yggdrasil.conf"),
		PublicPeersURL:   envOr("PUBLIC_PEERS_URL", "https://publicpeers.neilalexander.dev/publicnodes.json"),
		PeerListenPort:   envOr("PEER_LISTEN_PORT", "9001"),
		PublicAddress:    os.Getenv("PUBLIC_ADDRESS"),
		ListenAddr:       envOr("LISTEN_ADDR", ":8080"),
		BackendVersion:   "0.5.0",
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
