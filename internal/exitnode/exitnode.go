package exitnode

import "errors"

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
	// Remember whether forwarding was already on before we touched it, so
	// Disable can put it back instead of unconditionally forcing 0 — the
	// interface's forwarding flag may have been set by something other than us.
	// Only on the *first* enable: Enable is idempotent, and re-reading here
	// once we're already on would record our own value as the "prior" and make
	// Disable leave forwarding enabled forever.
	updates := map[string]any{"exit_node": true, "exit_sources": toAnySlice(sources)}
	if !savedExitIntent(statePath) {
		updates["forwarding_prior"] = readForwarding(IfName())
	}
	if err := setForwarding(IfName(), true); err != nil {
		return nil, err
	}
	if err := applyExitRules(BuildExitRules(IfName(), sources)); err != nil {
		return nil, err
	}
	WriteState(statePath, updates)
	return Status(statePath), nil
}

// Disable stops acting as an exit gateway. Idempotent.
func Disable(statePath string) (map[string]any, error) {
	sources := savedSources(statePath)
	if err := removeExitRules(BuildExitRules(IfName(), sources)); err != nil {
		return nil, err
	}
	// Restore the pre-Enable value rather than forcing 0.
	if err := setForwarding(IfName(), boolOr(ReadState(statePath)["forwarding_prior"], false)); err != nil {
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
		"forwarding":        readForwarding(IfName()),
		"interface":         IfName(),
		"scoped_to_members": ScopedToMembers(sources),
		"advertised_prefix": AdvertisedPrefix,
		"saved_intent":      savedExitIntent(statePath),
	}
}

// -----------------------------------------------------------------------------
// Client side: route this node's traffic through a remote exit node
// -----------------------------------------------------------------------------

// UseExitNode routes prefix (default all IPv6) through the exit node at address.
func UseExitNode(statePath, address, prefix string) (map[string]any, error) {
	if address == "" {
		return nil, &Error{"Exit node address is required"}
	}
	if prefix == "" {
		prefix = "::/0"
	}
	// The prefix is caller-supplied and becomes a kernel route, so validate it
	// here (platform-neutral, testable) rather than only inside netlink. This is
	// an IPv6-only product: an IPv4 or malformed CIDR is always a mistake, and
	// letting one through would install a route nothing else in the system
	// expects.
	if err := validateClientPrefix(prefix); err != nil {
		return nil, err
	}
	if err := addClientRoute(prefix, address, IfName()); err != nil {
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
		// Pass the saved gateway/interface so the delete matches the route we
		// installed rather than whatever currently owns this destination.
		delClientRoute(prefix, strOr(st["address"], ""), IfName()) // best-effort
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
