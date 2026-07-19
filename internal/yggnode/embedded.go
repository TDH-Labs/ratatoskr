package yggnode

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"

	gologme "github.com/gologme/log"
	"github.com/yggdrasil-network/yggdrasil-go/src/address"
	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/ipv6rwc"
	"github.com/yggdrasil-network/yggdrasil-go/src/multicast"
	"github.com/yggdrasil-network/yggdrasil-go/src/tun"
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
	core      *core.Core
	logger    core.Logger
	ifName    string // from config IfName; "none"/"dummy" ⇒ no kernel interface
	ifMTU     uint64 // from config IfMTU; 0 ⇒ platform default
	mcastIfs  []config.MulticastInterfaceConfig
	tun       *tun.TunAdapter
	multicast *multicast.Multicast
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
	return &EmbeddedNode{
		core:     c,
		logger:   logger,
		ifName:   cfg.IfName,
		ifMTU:    cfg.IfMTU,
		mcastIfs: cfg.MulticastInterfaces,
	}, nil
}

// StartTUN brings up the in-process kernel TUN wired to the core's packet
// interface, so the host's membership firewall, exit-node gateway and device
// reachability keep operating on a real interface (scope B — see
// EMBED_PROGRESS.md). The interface name and MTU come from the loaded config
// (IfName/IfMTU). Requires NET_ADMIN at runtime.
//
// An IfName of "none" or "dummy" deliberately runs the core WITHOUT creating a
// kernel interface (userspace-only) — upstream's own convention — which needs
// no privilege and is how this path is exercised off-Linux. Calling twice is a
// no-op.
func (n *EmbeddedNode) StartTUN() error {
	if n.core == nil {
		return errEmbeddedNotWired
	}
	if n.tun != nil {
		return nil
	}
	name := n.ifName
	if name == "" {
		name = "auto" // yggdrasil convention: pick an interface name automatically
	}
	mtu := n.ifMTU
	if mtu == 0 {
		mtu = tun.DefaultMTU()
	}
	rwc := ipv6rwc.NewReadWriteCloser(n.core)
	adapter, err := tun.New(rwc, n.logger, tun.InterfaceName(name), tun.InterfaceMTU(mtu))
	if err != nil {
		return fmt.Errorf("start TUN %q: %w", name, err)
	}
	n.tun = adapter
	return nil
}

// TUNStarted reports whether a kernel TUN interface is currently open (false for
// the "none"/"dummy" userspace path even after StartTUN).
func (n *EmbeddedNode) TUNStarted() bool {
	return n.tun != nil && n.tun.IsStarted()
}

// TUNName returns the real, OS-assigned name of the kernel TUN interface after
// a successful StartTUN (resolving "auto" to whatever name the platform
// actually picked), or "" if StartTUN was never called or used "none"/"dummy".
// internal/firewall and internal/exitnode learn the interface to operate on
// from the YGGDRASIL_IFNAME env var, independently of this node's config —
// callers driving an embedded node must feed this back into that env var (see
// server.buildNode) so those packages target the interface that actually
// exists rather than silently defaulting to "ygg0".
func (n *EmbeddedNode) TUNName() string {
	// tun.Name() panics on a "none"/"dummy" adapter (n.tun is non-nil but its
	// underlying iface was never set up) — TUNStarted() is the correct guard,
	// not a nil check on n.tun itself.
	if !n.TUNStarted() {
		return ""
	}
	return n.tun.Name()
}

// StartMulticast brings up LAN peer auto-discovery, mirroring upstream
// cmd/yggdrasil's multicast setup: each configured MulticastInterfaceConfig
// (interface-name regex, beacon/listen, port, priority, password) becomes a
// multicast.MulticastInterface option. An empty/absent config (or a config with
// no matching interfaces) is not an error — multicast simply announces on
// nothing, matching upstream behavior when no interface matches the regex.
// Calling twice is a no-op.
func (n *EmbeddedNode) StartMulticast() error {
	if n.core == nil {
		return errEmbeddedNotWired
	}
	if n.multicast != nil {
		return nil
	}
	options := make([]multicast.SetupOption, 0, len(n.mcastIfs))
	for _, intf := range n.mcastIfs {
		re, err := regexp.Compile(intf.Regex)
		if err != nil {
			return fmt.Errorf("invalid MulticastInterfaces regex %q: %w", intf.Regex, err)
		}
		options = append(options, multicast.MulticastInterface{
			Regex:    re,
			Beacon:   intf.Beacon,
			Listen:   intf.Listen,
			Port:     intf.Port,
			Priority: uint8(intf.Priority),
			Password: intf.Password,
		})
	}
	m, err := multicast.New(n.core, n.logger, options...)
	if err != nil {
		return fmt.Errorf("start multicast: %w", err)
	}
	n.multicast = m
	return nil
}

// MulticastStarted reports whether LAN peer discovery is currently running.
func (n *EmbeddedNode) MulticastStarted() bool {
	return n.multicast != nil && n.multicast.IsStarted()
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

// Close stops multicast and the TUN (if started) and the embedded core,
// releasing their goroutines, listeners and — where applicable — the kernel
// interface.
func (n *EmbeddedNode) Close() error {
	if n.multicast != nil {
		_ = n.multicast.Stop()
		n.multicast = nil
	}
	var err error
	if n.tun != nil {
		err = n.tun.Stop()
		n.tun = nil
	}
	if n.core != nil {
		n.core.Stop()
	}
	return err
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
