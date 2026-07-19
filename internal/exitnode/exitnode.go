package exitnode

import (
	"errors"

	"github.com/tdhlabs/ratatoskr/internal/ipv4block"
)

// ErrUnsupported is returned by the platform layer on non-Linux hosts.
var ErrUnsupported = errors.New("exit-node management requires Linux")

// Error is a user-facing exit-node error whose message is returned verbatim in
// the HTTP body, so it preserves the Python wording (incl. capitalization) that
// a bare errors.New would not.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// Platform operations are indirected through these vars so the enable/disable
// orchestration can be exercised with a fake in tests. The defaults are the
// real Linux implementations (platform_linux.go) or stubs (platform_stub.go).
var (
	setForwarding     = platformSetForwarding
	readForwarding    = platformReadForwarding
	applyExitRules    = platformApplyExitRules
	removeExitRules   = platformRemoveExitRules
	exitRulesPresent  = platformExitRulesPresent
	addClientRoute    = platformAddClientRoute
	delClientRoute    = platformDelClientRoute
	clientRouteActive = platformClientRouteActive
)

// -----------------------------------------------------------------------------
// Host side: act as an IPv6 exit gateway
// -----------------------------------------------------------------------------

// Enable turns this node into an IPv6 exit gateway. Idempotent. sources limits
// which mesh addresses may use the gateway (pass member addresses when
// membership is enforced); empty means the whole mesh.
func Enable(statePath string, sources []string) (map[string]any, error) {
	sources = defaultSources(sources)
	if err := setForwarding(true); err != nil {
		return nil, err
	}
	if err := applyExitRules(BuildExitRules(IfName(), sources)); err != nil {
		return nil, err
	}
	// Defense-in-depth: while this node acts as an IPv6 gateway, also ensure it
	// never forwards IPv4 (nothing legitimately does today) unless authorized.
	if err := ipv4block.EnsureGatewayBlocked(statePath); err != nil {
		return nil, err
	}
	WriteState(statePath, map[string]any{"exit_node": true, "exit_sources": toAnySlice(sources)})
	return Status(statePath), nil
}

// Disable stops acting as an exit gateway. Idempotent.
func Disable(statePath string) (map[string]any, error) {
	sources := savedSources(statePath)
	if err := removeExitRules(BuildExitRules(IfName(), sources)); err != nil {
		return nil, err
	}
	if err := setForwarding(false); err != nil {
		return nil, err
	}
	// The IPv4 defensive-block guarantee only matters while the gateway is on.
	if err := ipv4block.TeardownGatewayBlock(statePath); err != nil {
		return nil, err
	}
	WriteState(statePath, map[string]any{"exit_node": false})
	return Status(statePath), nil
}

// Status reports gateway state from live rules plus saved intent.
func Status(statePath string) map[string]any {
	sources := savedSources(statePath)
	return map[string]any{
		"enabled":           exitRulesPresent(BuildExitRules(IfName(), sources)),
		"forwarding":        readForwarding(),
		"interface":         IfName(),
		"scoped_to_members": ScopedToMembers(sources),
		"advertised_prefix": AdvertisedPrefix,
		"saved_intent":      savedExitIntent(statePath),
	}
}

// -----------------------------------------------------------------------------
// Client side: route this node's traffic through a remote exit node
// -----------------------------------------------------------------------------

// UseExitNode routes prefix (default all IPv6) through the exit node at
// address. peers is the current live peer list (the caller's job to fetch
// fresh — see internal/server/exit.go): it arms the outbound IPv4 kill switch
// with an allow-list covering active peer connections, so client-exit's
// leak-prevention doesn't sever the node's own mesh connectivity.
func UseExitNode(statePath, address, prefix string, peers []ipv4block.PeerAddr) (map[string]any, error) {
	if address == "" {
		return nil, &Error{"Exit node address is required"}
	}
	if prefix == "" {
		prefix = "::/0"
	}
	if err := addClientRoute(prefix, address, IfName()); err != nil {
		return nil, err
	}
	if err := ipv4block.EnsureClientKillSwitch(statePath, peers); err != nil {
		return nil, err
	}
	WriteState(statePath, map[string]any{"client_exit": map[string]any{"address": address, "prefix": prefix}})
	return ClientStatus(statePath), nil
}

// ClearExitNode stops routing through a remote exit node. Idempotent.
func ClearExitNode(statePath string) (map[string]any, error) {
	st := savedClientState(statePath)
	prefix := strOr(st["prefix"], "::/0")
	if len(st) > 0 {
		delClientRoute(prefix) // best-effort
	}
	// The kill switch only matters while client-exit is active.
	if err := ipv4block.TeardownClientKillSwitch(statePath); err != nil {
		return nil, err
	}
	WriteState(statePath, map[string]any{"client_exit": map[string]any{}})
	return ClientStatus(statePath), nil
}

// ClientStatus reports whether this node routes through a remote exit node.
func ClientStatus(statePath string) map[string]any {
	st := savedClientState(statePath)
	address := strOr(st["address"], "")
	prefix := strOr(st["prefix"], "::/0")
	active := false
	if address != "" {
		active = clientRouteActive(prefix, address)
	}
	return map[string]any{
		"enabled":      active,
		"exit_address": anyOrNil(address),
		"prefix":       prefix,
		"interface":    IfName(),
	}
}

func anyOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}
