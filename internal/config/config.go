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
	PublicPeersURL   string
	PeerListenPort   string
	PublicAddress    string
	ListenAddr       string
	JoinListenAddr   string // second listener: join-request only (see server.joinRoutes)
	BackendVersion   string
	CORSOrigins      string // "*" or a comma-separated allowlist
	MaxBodyBytes     int64  // inbound request body cap
	RateLimitRPS     float64
	RateLimitBurst   int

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
		PublicPeersURL:   envOr("PUBLIC_PEERS_URL", "https://publicpeers.neilalexander.dev/publicnodes.json"),
		PeerListenPort:   envOr("PEER_LISTEN_PORT", "9001"),
		PublicAddress:    os.Getenv("PUBLIC_ADDRESS"),
		ListenAddr:       listenAddr(),
		JoinListenAddr:   joinListenAddr(),
		BackendVersion:   "0.5.0",
		CORSOrigins:      envOr("RATATOSKR_CORS_ORIGINS", ""),           // "" = same-origin only; set "*" to opt into cross-origin remote control
		MaxBodyBytes:     envOrInt64("RATATOSKR_MAX_BODY_BYTES", 1<<20), // 1 MiB
		RateLimitRPS:     envOrFloat("RATATOSKR_RATE_LIMIT_RPS", 20),
		RateLimitBurst:   int(envOrInt64("RATATOSKR_RATE_LIMIT_BURST", 40)),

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

// joinListenAddr resolves the address for the join-request-only listener.
//
// This exists so the membership firewall can finally restrict the management
// port. A device that hasn't joined yet is by definition not a member, but it
// still has to reach POST /api/network/join-request to ask — and nftables
// cannot match an HTTP path, so as long as join-request shared the management
// port, that port had to stay open to the whole mesh and enforcement protected
// nothing on it. Splitting the one endpoint every stranger needs onto its own
// port lets the firewall open exactly that port and scope everything else to
// members.
func joinListenAddr() string {
	if v := os.Getenv("JOIN_LISTEN_ADDR"); v != "" {
		return v
	}
	if p := os.Getenv("JOIN_PORT"); p != "" {
		return ":" + p
	}
	return ":8081"
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envOrInt64(key string, def int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func envOrFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}
