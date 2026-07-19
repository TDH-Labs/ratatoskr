package ipv4block

import "errors"

// ErrUnsupported is returned by the platform layer on non-Linux hosts,
// mirroring exitnode.ErrUnsupported (kept build-tag-independent, unlike the
// platform_stub.go/platform_linux.go split, so it's usable from tests
// regardless of which platform file is compiled in).
var ErrUnsupported = errors.New("ipv4 blocking requires Linux")

// Platform operations are indirected through these vars, exactly like
// internal/exitnode's own pattern, so the orchestration below is testable
// with a fake.
var (
	applyGatewayBlock   = platformApplyGatewayBlock
	removeGatewayBlock  = platformRemoveGatewayBlock
	gatewayBlockPresent = platformGatewayBlockPresent
	setIPv4Forwarding   = platformSetIPv4Forwarding
	readIPv4Forwarding  = platformReadIPv4Forwarding
	applyKillSwitch     = platformApplyKillSwitch
	removeKillSwitch    = platformRemoveKillSwitch
	killSwitchPresent   = platformKillSwitchPresent
)

// State keys, colocated in the same commander-state.json internal/exitnode
// reads/writes (via its own ReadState/WriteState — this package keeps a local
// copy, see state.go, to avoid an import cycle) rather than a new file —
// these are conceptually siblings of exit_node/client_exit.
const (
	stateGatewayAuthorized = "ipv4_gateway_authorized"
	stateClientAuthorized  = "ipv4_client_authorized"
)

func gatewayAuthorized(statePath string) bool {
	return boolOr(readState(statePath)[stateGatewayAuthorized], false)
}

func clientAuthorized(statePath string) bool {
	return boolOr(readState(statePath)[stateClientAuthorized], false)
}

// boolOr mirrors exitnode's own unexported helper of the same name — small,
// deliberate duplication across sibling packages rather than exporting an
// internal helper, matching this codebase's existing precedent (e.g. IfName()
// is independently defined in both firewall.go and exitnode.go already).
func boolOr(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

// -----------------------------------------------------------------------------
// Gateway side: defensive IPv4-forwarding block, tied to exitnode.Enable/Disable
// -----------------------------------------------------------------------------

// EnsureGatewayBlocked installs the defensive IPv4-forwarding block (sysctl +
// nftables drop-policy table) unless gateway IPv4 has been authorized, in
// which case any existing block is removed instead. Called from
// exitnode.Enable after the IPv6 gateway rules succeed. Idempotent.
func EnsureGatewayBlocked(statePath string) error {
	if gatewayAuthorized(statePath) {
		return removeGateway()
	}
	if err := setIPv4Forwarding(false); err != nil {
		return err
	}
	return applyGatewayBlock(BuildGatewayRules())
}

func removeGateway() error {
	if err := setIPv4Forwarding(true); err != nil {
		return err
	}
	return removeGatewayBlock()
}

// TeardownGatewayBlock removes the defensive block if one is currently
// installed (a no-op otherwise — presence checks never error, even on an
// unsupported platform, so this is safe to call unconditionally from
// exitnode.Disable regardless of whether EnsureGatewayBlocked ever actually
// ran). Once the gateway itself is off, the guarantee no longer applies.
func TeardownGatewayBlock(statePath string) error {
	if !gatewayBlockPresent() {
		return nil
	}
	return removeGatewayBlock()
}

// GatewayStatus reports live block state plus the saved authorization flag,
// mirroring exitnode's "live state is authoritative" Status() convention.
func GatewayStatus(statePath string) map[string]any {
	authorized := gatewayAuthorized(statePath)
	return map[string]any{
		"authorized": authorized,
		"blocked":    gatewayBlockPresent(),
		"forwarding": readIPv4Forwarding(),
	}
}

// SetGatewayAuthorized flips the gateway authorization flag and, if the
// exit-node gateway is currently enabled, immediately reconciles the block to
// match the new flag (rather than waiting for the next Enable call).
func SetGatewayAuthorized(statePath string, authorized bool, gatewayCurrentlyEnabled bool) (map[string]any, error) {
	writeState(statePath, map[string]any{stateGatewayAuthorized: authorized})
	if gatewayCurrentlyEnabled {
		if err := EnsureGatewayBlocked(statePath); err != nil {
			return nil, err
		}
	}
	return GatewayStatus(statePath), nil
}

// -----------------------------------------------------------------------------
// Client side: outbound IPv4 kill switch, tied to exitnode.UseExitNode/ClearExitNode
// -----------------------------------------------------------------------------

// EnsureClientKillSwitch installs the outbound IPv4 kill switch (allow-listing
// peers) unless client IPv4 has been authorized. Called from
// exitnode.UseExitNode after the client route succeeds. Idempotent.
func EnsureClientKillSwitch(statePath string, peers []PeerAddr) error {
	if clientAuthorized(statePath) {
		return removeKillSwitch()
	}
	return applyKillSwitch(BuildKillSwitchRules(peers))
}

// TeardownClientKillSwitch removes the kill switch if one is currently
// installed (a no-op otherwise — same presence-check-first safety as
// TeardownGatewayBlock). Called from exitnode.ClearExitNode.
func TeardownClientKillSwitch(statePath string) error {
	if !killSwitchPresent() {
		return nil
	}
	return removeKillSwitch()
}

// RefreshClientAllowlist recomputes and re-applies the kill switch's peer
// allow-list from a fresh peer list. No-op if the kill switch isn't currently
// installed (client-exit not active, or IPv4 already authorized) — cheap to
// call unconditionally from peer add/remove handlers.
func RefreshClientAllowlist(statePath string, peers []PeerAddr) error {
	if !killSwitchPresent() {
		return nil
	}
	if clientAuthorized(statePath) {
		return nil
	}
	return applyKillSwitch(BuildKillSwitchRules(peers))
}

// ClientStatus reports live kill-switch state, the saved authorization flag,
// and the currently allow-listed peers (for operator visibility). peers and
// unresolvedHosts are the two return values of a single ExtractPeerIPv4s call
// the caller already made — passed in rather than recomputed here so this
// function stays a pure reporter, not a second fetch of live peer data.
func ClientStatus(statePath string, peers []PeerAddr, unresolvedHosts []string) map[string]any {
	allowed := make([]string, 0, len(peers))
	for _, p := range peers {
		allowed = append(allowed, p.IP.String())
	}
	return map[string]any{
		"authorized":            clientAuthorized(statePath),
		"blocked":               killSwitchPresent(),
		"allowlisted_peers":     allowed,
		"unresolved_peer_hosts": unresolvedHosts,
	}
}

// SetClientAuthorized flips the client authorization flag and, if client-exit
// is currently active, immediately reconciles the kill switch to match.
func SetClientAuthorized(statePath string, authorized bool, clientExitCurrentlyActive bool, peers []PeerAddr, unresolvedHosts []string) (map[string]any, error) {
	writeState(statePath, map[string]any{stateClientAuthorized: authorized})
	if clientExitCurrentlyActive {
		if err := EnsureClientKillSwitch(statePath, peers); err != nil {
			return nil, err
		}
	}
	return ClientStatus(statePath, peers, unresolvedHosts), nil
}
