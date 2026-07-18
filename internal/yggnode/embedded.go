package yggnode

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"

	gologme "github.com/gologme/log"
	"github.com/yggdrasil-network/yggdrasil-go/src/address"
	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/version"
)

// errEmbeddedNotWired guards methods called on a zero-value EmbeddedNode (no
// core constructed). A node built via NewEmbeddedNode never returns it.
var errEmbeddedNotWired = errors.New(
	"yggnode: embedded core not constructed (use NewEmbeddedNode)")

// EmbeddedNode backs Node with an in-process *core.Core instead of talking to a
// separate yggdrasil daemon over an admin socket. It reads the same on-disk
// yggdrasil.conf (preserving PrivateKey → identity) and reproduces the four
// admin-response shapes the HTTP layer consumes. Phase 2 wires identity + peers;
// the in-process kernel TUN (so the host firewall/exit-node/device paths keep
// working) lands in Phase 3. See EMBED_PROGRESS.md.
type EmbeddedNode struct {
	core *core.Core
}

// embeddedBuild* mirror the pinned yggdrasil-go module version and are reported
// for /api/self's build_name/build_version when the upstream version vars were
// not injected via -ldflags (our default build). Keep embeddedBuildVersion in
// sync with the yggdrasil-go version in go.mod.
const (
	embeddedBuildName    = "yggdrasil"
	embeddedBuildVersion = "0.5.14"
)

// NewLogger returns a gologme logger (the type core.New expects) writing to w
// with error/warn/info levels enabled, matching the daemon's default verbosity.
// Pass io.Discard for a silent node (e.g. in tests).
func NewLogger(w io.Writer) *gologme.Logger {
	l := gologme.New(w, "", gologme.LstdFlags)
	l.EnableLevel("error")
	l.EnableLevel("warn")
	l.EnableLevel("info")
	return l
}

// NewEmbeddedNode builds and starts an in-process Yggdrasil core from the config
// file at configPath, preserving the on-disk PrivateKey. The mapping from
// NodeConfig to core.SetupOptions faithfully mirrors upstream cmd/yggdrasil so
// peering, listen addresses, allowed keys and nodeinfo behave identically. The
// caller must Close() the node to release its goroutines and listeners.
func NewEmbeddedNode(configPath string, logger core.Logger) (*EmbeddedNode, error) {
	f, err := os.Open(configPath)
	if err != nil {
		return nil, fmt.Errorf("open yggdrasil config: %w", err)
	}
	defer f.Close()

	cfg, err := LoadNodeConfig(f)
	if err != nil {
		return nil, err
	}
	c, err := coreFromConfig(cfg, logger)
	if err != nil {
		return nil, err
	}
	return &EmbeddedNode{core: c}, nil
}

// LoadNodeConfig parses a Yggdrasil JSON/HJSON config (as written on disk by the
// existing entrypoint) into a *config.NodeConfig, preserving PrivateKey and
// deriving the node certificate from it. ReadFrom seeds sane defaults for any
// absent field, so a minimal config still yields a usable node.
func LoadNodeConfig(r io.Reader) (*config.NodeConfig, error) {
	cfg := new(config.NodeConfig)
	if _, err := cfg.ReadFrom(r); err != nil {
		return nil, fmt.Errorf("parse yggdrasil config: %w", err)
	}
	return cfg, nil
}

// coreFromConfig maps a NodeConfig onto core.SetupOptions and constructs the
// Core. This is a direct port of upstream cmd/yggdrasil's node setup block.
func coreFromConfig(cfg *config.NodeConfig, logger core.Logger) (*core.Core, error) {
	// Only route Yggdrasil-range (0200::/7) destinations, same as the daemon.
	iprange := net.IPNet{IP: net.ParseIP("200::"), Mask: net.CIDRMask(7, 128)}
	options := []core.SetupOption{
		core.NodeInfo(cfg.NodeInfo),
		core.NodeInfoPrivacy(cfg.NodeInfoPrivacy),
		core.PeerFilter(func(ip net.IP) bool { return !iprange.Contains(ip) }),
	}
	for _, addr := range cfg.Listen {
		options = append(options, core.ListenAddress(addr))
	}
	for _, peer := range cfg.Peers {
		options = append(options, core.Peer{URI: peer})
	}
	if cfg.GroupPassword != "" {
		options = append(options, core.GroupPassword(cfg.GroupPassword))
	}
	for intf, peers := range cfg.InterfacePeers {
		for _, peer := range peers {
			options = append(options, core.Peer{URI: peer, SourceInterface: intf})
		}
	}
	for _, allowed := range cfg.AllowedPublicKeys {
		k, err := hex.DecodeString(allowed)
		if err != nil {
			return nil, fmt.Errorf("invalid AllowedPublicKey %q: %w", allowed, err)
		}
		options = append(options, core.AllowedPublicKey(k))
	}
	return core.New(cfg.Certificate, logger, options...)
}

// Close stops the embedded core, releasing its goroutines and listeners.
func (n *EmbeddedNode) Close() error {
	if n.core != nil {
		n.core.Stop()
	}
	return nil
}

// Self reproduces the getSelf admin response: address/key/subnet from the core's
// self-certifying identity, routing_entries from the DHT, and build info from
// the pinned module (or -ldflags-injected values).
func (n *EmbeddedNode) Self() (map[string]any, error) {
	if n.core == nil {
		return nil, errEmbeddedNotWired
	}
	self := n.core.GetSelf()
	subnet := n.core.Subnet() // *IPNet.String needs an addressable value
	return map[string]any{
		"address":         n.core.Address().String(),
		"key":             hex.EncodeToString(n.core.PublicKey()),
		"subnet":          subnet.String(),
		"routing_entries": self.RoutingEntries,
		"build_name":      buildName(),
		"build_version":   buildVersion(),
	}, nil
}

// Peers reproduces the getPeers admin response ({"peers":[...]}), each peer
// carrying the fields normalizePeer (HTTP layer) reads.
func (n *EmbeddedNode) Peers() (map[string]any, error) {
	if n.core == nil {
		return nil, errEmbeddedNotWired
	}
	infos := n.core.GetPeers()
	peers := make([]any, 0, len(infos))
	for _, p := range infos {
		peers = append(peers, peerToMap(p))
	}
	return map[string]any{"peers": peers}, nil
}

// AddPeer adds a persistent peer by URI, effective immediately (mirrors the
// daemon's addPeer). sintf is empty for normal (non-link-local) peers.
func (n *EmbeddedNode) AddPeer(uri string) error {
	if n.core == nil {
		return errEmbeddedNotWired
	}
	u, err := url.Parse(uri)
	if err != nil {
		return fmt.Errorf("parse peer URI %q: %w", uri, err)
	}
	return n.core.AddPeer(u, "")
}

// RemovePeer removes a persistent peer by URI (mirrors the daemon's removePeer).
func (n *EmbeddedNode) RemovePeer(uri string) error {
	if n.core == nil {
		return errEmbeddedNotWired
	}
	u, err := url.Parse(uri)
	if err != nil {
		return fmt.Errorf("parse peer URI %q: %w", uri, err)
	}
	return n.core.RemovePeer(u, "")
}

// peerToMap converts a core.PeerInfo into the raw-peer map the HTTP layer's
// normalizePeer consumes. The peer's Yggdrasil address is derived from its
// public key (self-certifying), matching what the admin socket reports.
func peerToMap(p core.PeerInfo) map[string]any {
	m := map[string]any{
		"uri":        p.URI,
		"port":       p.Port,
		"priority":   p.Priority,
		"cost":       p.Cost,
		"up":         p.Up,
		"inbound":    p.Inbound,
		"uptime":     p.Uptime.Seconds(),
		"bytes_sent": p.TXBytes,
		"bytes_recv": p.RXBytes,
		"latency_ms": float64(p.Latency.Nanoseconds()) / 1e6,
	}
	if len(p.Key) > 0 {
		m["key"] = hex.EncodeToString(p.Key)
		m["address"] = net.IP(address.AddrForKey(p.Key)[:]).String()
	} else {
		m["key"] = ""
		m["address"] = ""
	}
	return m
}

func buildName() string {
	if n := version.BuildName(); n != "unknown" {
		return n
	}
	return embeddedBuildName
}

func buildVersion() string {
	if v := version.BuildVersion(); v != "unknown" {
		return v
	}
	return embeddedBuildVersion
}

// compile-time assertion that EmbeddedNode satisfies Node.
var _ Node = (*EmbeddedNode)(nil)
