package config

import (
	"os"
	"path/filepath"
	"strconv"
)

// Config holds all runtime configuration, populated from environment variables
// with the same names as the Python backend.
type Config struct {
	FrontendBuildDir string
	YggdrasilSocket  string
	YggdrasilConfig  string
	EmbeddedYgg      bool // EMBEDDED_YGG: run the Yggdrasil core in-process instead of over the admin socket
	PublicPeersURL   string
	PeerListenPort   string
	PublicAddress    string
	ListenAddr       string
	BackendVersion   string
	CORSOrigins      string // "*" or a comma-separated allowlist

	// State files (credentials/membership/devices), mirroring the Python
	// COMMANDER_* env vars.
	NetworkStateFile string // commander-network.json (holds the network key)
	AdminsStateFile  string // commander-admins.json (salted token hashes)
	AuditFile        string // commander-audit.log
	DevicesFile      string // commander-devices.json
	StateFile        string // commander-state.json (exit-node/client-exit)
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
		EmbeddedYgg:      envBool("EMBEDDED_YGG", false),
		PublicPeersURL:   envOr("PUBLIC_PEERS_URL", "https://publicpeers.neilalexander.dev/publicnodes.json"),
		PeerListenPort:   envOr("PEER_LISTEN_PORT", "9001"),
		PublicAddress:    os.Getenv("PUBLIC_ADDRESS"),
		ListenAddr:       listenAddr(),
		BackendVersion:   "0.5.0",
		CORSOrigins:      envOr("RATATOSKR_CORS_ORIGINS", "*"),

		NetworkStateFile: envOr("COMMANDER_NETWORK", "/etc/yggdrasil/commander-network.json"),
		AdminsStateFile:  envOr("COMMANDER_ADMINS", "/etc/yggdrasil/commander-admins.json"),
		AuditFile:        envOr("COMMANDER_AUDIT", "/etc/yggdrasil/commander-audit.log"),
		DevicesFile:      envOr("COMMANDER_DEVICES", "/etc/yggdrasil/commander-devices.json"),
		StateFile:        envOr("COMMANDER_STATE", "/etc/yggdrasil/commander-state.json"),
	}
}

// listenAddr resolves the HTTP listen address: LISTEN_ADDR if set, else ":PORT"
// (mirroring the Python backend / docker-compose PORT env), else ":8080".
func listenAddr() string {
	if v := os.Getenv("LISTEN_ADDR"); v != "" {
		return v
	}
	if p := os.Getenv("PORT"); p != "" {
		return ":" + p
	}
	return ":8080"
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envBool parses a boolean env var (accepting Go's usual true/false/1/0/t/f
// spellings), falling back to def when unset or unparseable.
func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
