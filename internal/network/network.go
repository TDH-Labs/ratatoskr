// Package network implements Ratatoskr's sovereign membership layer: an
// ed25519 "network key" signs a versioned roster of member devices. Members pin
// the network public key at join time and verify every roster against it, so no
// third party can forge membership. Its canonical-JSON signing (canonical.go)
// is byte-compatible with the original Python implementation, so rosters signed
// by either verify in the other.
package network

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// stateMu serializes read-modify-write access to the network state file
// across every mutating operation below. Each does an unlocked Load, mutates
// an in-memory copy, then Saves; without a lock, concurrent requests (e.g.
// two Approve calls for different pending devices) can each read the same
// pre-mutation state and silently lose one another's write.
var stateMu sync.Mutex

const (
	RoleNone   = "none"
	RoleOwner  = "owner"  // holds the network private key
	RoleMember = "member" // holds only the pinned public key + cached roster
)

const (
	// maxPendingRequests caps AddJoinRequest's pending list: it's open/
	// unauthenticated by design (a prospective member has no credential yet),
	// so without a cap the state file could grow unboundedly.
	maxPendingRequests = 50
	// pendingTTL prunes join requests nobody ever approved/denied, so the
	// list stays bounded over time even absent an explicit cap hit.
	pendingTTL = 24 * time.Hour
)

// NetworkError is returned for invalid membership operations.
type NetworkError struct{ Msg string }

func (e *NetworkError) Error() string { return e.Msg }

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05-07:00")
}

// -----------------------------------------------------------------------------
// State persistence
// -----------------------------------------------------------------------------

// LoadState reads the membership state, returning {"role":"none"} for a missing
// or unparseable file (mirroring the Python load_state).
func LoadState(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{"role": RoleNone}
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		return map[string]any{"role": RoleNone}
	}
	return state
}

// SaveState writes the state atomically with 0600 perms (it carries the network
// private key when this node is the owner).
func SaveState(path string, state map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(state); err != nil {
		return &NetworkError{"Could not write network state: " + err.Error()}
	}
	out := bytes.TrimRight(buf.Bytes(), "\n")
	// A unique temp name (not a predictable "path.tmp") so a pre-planted
	// symlink can't redirect the write (this file carries the network private
	// key when this node is the owner).
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return &NetworkError{"Could not write network state: " + err.Error()}
	}
	name := tmp.Name()
	_, werr := tmp.Write(out)
	cerr := tmp.Close()
	if werr != nil {
		os.Remove(name)
		return &NetworkError{"Could not write network state: " + werr.Error()}
	}
	if cerr != nil {
		os.Remove(name)
		return &NetworkError{"Could not write network state: " + cerr.Error()}
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return &NetworkError{"Could not write network state: " + err.Error()}
	}
	return nil
}

// -----------------------------------------------------------------------------
// Roster signing / verification
// -----------------------------------------------------------------------------

// SignRoster returns body plus a detached ed25519 signature (hex) over its
// canonical encoding, using the 32-byte seed (hex) as the signing key.
func SignRoster(body map[string]any, signingKeyHex string) (map[string]any, error) {
	seed, err := hex.DecodeString(signingKeyHex)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, &NetworkError{"Invalid network key"}
	}
	msg, err := canonical(body)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), msg)
	out := make(map[string]any, len(body)+1)
	for k, v := range body {
		out[k] = v
	}
	out["signature"] = hex.EncodeToString(sig)
	return out, nil
}

// VerifyRoster checks a roster's signature against the network public key
// (networkID, hex). It returns false — never an error — for any malformed or
// mismatched input, matching the Python verify_roster.
func VerifyRoster(roster map[string]any, networkID string) bool {
	if roster == nil {
		return false
	}
	sigHex, ok := roster["signature"].(string)
	if !ok {
		return false
	}
	body := make(map[string]any, len(roster))
	for k, v := range roster {
		if k != "signature" {
			body[k] = v
		}
	}
	if mstr(body, "network_id") != networkID {
		return false
	}
	pub, err := hex.DecodeString(networkID)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	msg, err := canonical(body)
	if err != nil {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), msg, sig)
}

// Fingerprint is a short, human-verifiable rendering of the network key.
func Fingerprint(networkID string) string {
	h := []rune(toLower(networkID))
	n := len(h)
	if n > 16 {
		n = 16
	}
	groups := []string{}
	for i := 0; i < n; i += 4 {
		end := i + 4
		if end > n {
			end = n
		}
		groups = append(groups, string(h[i:end]))
	}
	return join(groups, ":")
}

// -----------------------------------------------------------------------------
// Owner operations
// -----------------------------------------------------------------------------

func buildAndSign(state map[string]any) error {
	prev := 0
	if r := asMap(state["roster"]); r != nil {
		prev = toInt(r["version"])
	}
	body := map[string]any{
		"network_id": state["network_id"],
		"version":    prev + 1,
		"updated":    nowISO(),
		"members":    state["members"],
	}
	roster, err := SignRoster(body, mstr(state, "network_privkey"))
	if err != nil {
		return err
	}
	state["roster"] = roster
	return nil
}

// CreateNetwork generates a new network key and makes this node its owner.
func CreateNetwork(path, selfName, yggAddr, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleNone {
		return nil, &NetworkError{"This node already belongs to a network"}
	}
	if selfName == "" || yggAddr == "" || nodeKey == "" {
		return nil, &NetworkError{"Node identity (name, address, key) is required"}
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, &NetworkError{"Could not generate network key"}
	}
	priv := ed25519.NewKeyFromSeed(seed)
	networkID := hex.EncodeToString(priv[ed25519.SeedSize:])
	now := nowISO()

	state = map[string]any{
		"role":            RoleOwner,
		"network_id":      networkID,
		"network_privkey": hex.EncodeToString(seed),
		"self":            map[string]any{"name": selfName, "ygg_address": yggAddr, "node_key": nodeKey},
		"members": []any{map[string]any{
			"name": selfName, "ygg_address": yggAddr, "node_key": nodeKey,
			"role": RoleOwner, "added": now,
		}},
		"pending":     []any{},
		"enforcement": false,
	}
	if err := buildAndSign(state); err != nil {
		return nil, err
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// AddJoinRequest queues an incoming join request on the owner.
func AddJoinRequest(path, name, yggAddr, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleOwner {
		return nil, &NetworkError{"This node does not own a network"}
	}
	for _, m := range members(state) {
		if mstr(asMap(m), "node_key") == nodeKey {
			return nil, &NetworkError{"Device is already a member"}
		}
	}
	pending := prunePending(toList(state["pending"]))
	state["pending"] = pending

	// Dedup on address as well as node_key: keyed on node_key alone, one mesh
	// identity could occupy every slot in the pending list by rotating its
	// claimed node_key. The HTTP layer binds ygg_address to the request's real
	// (self-certifying) source address, so one address == one slot.
	for _, p := range pending {
		pm := asMap(p)
		if mstr(pm, "node_key") == nodeKey || (yggAddr != "" && mstr(pm, "ygg_address") == yggAddr) {
			SaveState(path, state)                          // persist the prune even on the dedup path
			return map[string]any{"status": "pending"}, nil // already queued
		}
	}
	if len(pending) >= maxPendingRequests {
		SaveState(path, state) // persist the prune even though this one is refused
		return nil, &NetworkError{"Too many pending join requests; try again later"}
	}
	pending = append(pending, map[string]any{
		"name": name, "ygg_address": yggAddr, "node_key": nodeKey, "requested": nowISO(),
	})
	state["pending"] = pending
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return map[string]any{"status": "pending"}, nil
}

// prunePending drops join requests older than pendingTTL. An unparseable
// "requested" timestamp is kept rather than dropped, so a request is never
// silently lost to a formatting quirk.
func prunePending(pending []any) []any {
	cutoff := time.Now().UTC().Add(-pendingTTL)
	out := make([]any, 0, len(pending))
	for _, p := range pending {
		t, err := time.Parse("2006-01-02T15:04:05-07:00", mstr(asMap(p), "requested"))
		if err != nil || t.After(cutoff) {
			out = append(out, p)
		}
	}
	return out
}

// Approve promotes a pending request to a member and re-signs the roster.
func Approve(path, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleOwner {
		return nil, &NetworkError{"This node does not own a network"}
	}
	var req map[string]any
	for _, p := range toList(state["pending"]) {
		if mstr(asMap(p), "node_key") == nodeKey {
			req = asMap(p)
			break
		}
	}
	if req == nil {
		return nil, &NetworkError{"No pending request for that device"}
	}
	state["members"] = append(members(state), map[string]any{
		"name": req["name"], "ygg_address": req["ygg_address"],
		"node_key": req["node_key"], "role": RoleMember, "added": nowISO(),
	})
	state["pending"] = dropByNodeKey(toList(state["pending"]), nodeKey)
	if err := buildAndSign(state); err != nil {
		return nil, err
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// Deny drops a pending join request.
func Deny(path, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleOwner {
		return nil, &NetworkError{"This node does not own a network"}
	}
	state["pending"] = dropByNodeKey(toList(state["pending"]), nodeKey)
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return map[string]any{"status": "denied"}, nil
}

// Revoke removes a member and re-signs the roster.
func Revoke(path, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleOwner {
		return nil, &NetworkError{"This node does not own a network"}
	}
	if mstr(asMap(state["self"]), "node_key") == nodeKey {
		return nil, &NetworkError{"The owner cannot revoke itself"}
	}
	ms := members(state)
	kept := dropByNodeKey(ms, nodeKey)
	if len(kept) == len(ms) {
		return nil, &NetworkError{"Member not found"}
	}
	state["members"] = kept
	if err := buildAndSign(state); err != nil {
		return nil, err
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// ExportKey returns the network private key for backup / handing to a co-admin.
func ExportKey(path, passphrase string) (map[string]any, error) {
	state := LoadState(path)
	if role(state) != RoleOwner {
		return nil, &NetworkError{"Only an owner can export the network key"}
	}
	if passphrase == "" {
		return nil, &NetworkError{"A passphrase is required to export the network key"}
	}
	seed, err := hex.DecodeString(mstr(state, "network_privkey"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, &NetworkError{"Invalid network key"}
	}
	ciphertext, salt, err := encryptSeed(seed, passphrase)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"network_id":        state["network_id"],
		"encrypted_privkey": ciphertext,
		"salt":              salt,
		"roster":            state["roster"],
	}, nil
}

// ImportKey makes this node a co-owner by importing the network private key,
// decrypting it with passphrase (see ExportKey).
func ImportKey(path, encryptedPrivkey, passphrase, salt, selfName, yggAddr, nodeKey string, roster map[string]any) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleNone {
		return nil, &NetworkError{"This node already belongs to a network"}
	}
	if passphrase == "" {
		return nil, &NetworkError{"A passphrase is required to import the network key"}
	}
	seed, err := decryptSeed(encryptedPrivkey, salt, passphrase)
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, &NetworkError{"Invalid network key"}
	}
	networkPrivkey := hex.EncodeToString(seed)
	priv := ed25519.NewKeyFromSeed(seed)
	networkID := hex.EncodeToString(priv[ed25519.SeedSize:])

	var ms []any
	if roster != nil {
		ms = toList(roster["members"])
	}
	if len(ms) == 0 {
		ms = []any{map[string]any{
			"name": selfName, "ygg_address": yggAddr, "node_key": nodeKey,
			"role": RoleOwner, "added": nowISO(),
		}}
	}
	state = map[string]any{
		"role":            RoleOwner,
		"network_id":      networkID,
		"network_privkey": networkPrivkey,
		"self":            map[string]any{"name": selfName, "ygg_address": yggAddr, "node_key": nodeKey},
		"members":         ms,
		"pending":         []any{},
		"enforcement":     false,
	}
	// Seed the imported roster (once verified against the key we just derived)
	// so buildAndSign continues its version chain instead of restarting at 1 —
	// without this, a co-owner re-signing after import silently rewinds the
	// version number, which every existing member's ApplySyncedRoster would
	// then reject as older than what they've already cached.
	if roster != nil && VerifyRoster(roster, networkID) {
		state["roster"] = roster
	}
	if err := buildAndSign(state); err != nil {
		return nil, err
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// -----------------------------------------------------------------------------
// Member operations
// -----------------------------------------------------------------------------

// Join pins a network and records intent to join (the request to the owner is
// sent separately by the app layer).
func Join(path, networkID, ownerAddr, selfName, yggAddr, nodeKey string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	old := LoadState(path)
	if role(old) != RoleNone {
		return nil, &NetworkError{"This node already belongs to a network"}
	}
	pub, err := hex.DecodeString(networkID)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, &NetworkError{"Invalid network id"}
	}
	state := map[string]any{
		"role":           RoleMember,
		"network_id":     networkID,
		"owner_address":  ownerAddr,
		"self":           map[string]any{"name": selfName, "ygg_address": yggAddr, "node_key": nodeKey},
		"roster":         nil,
		"enforcement":    false,
		"joined_pending": true,
	}
	// Carry a version floor forward only when rejoining the *same* network
	// this node previously Left — a different network's roster legitimately
	// starts at version 1 and must not be blocked by an unrelated floor.
	if floor := toInt(old["min_roster_version"]); floor > 0 && mstr(old, "min_roster_network_id") == networkID {
		state["min_roster_version"] = floor
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// ApplySyncedRoster verifies and caches a roster pulled from the owner.
func ApplySyncedRoster(path string, roster map[string]any) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) != RoleMember {
		return nil, &NetworkError{"Only members sync rosters"}
	}
	if !VerifyRoster(roster, mstr(state, "network_id")) {
		return nil, &NetworkError{"Roster signature verification failed"}
	}
	// A same-version, different-content roster from a legitimate co-owner is
	// accepted (strict <, not <=): a co-owner already holds the network
	// private key and can rewrite the roster at version+1 anyway, so
	// rejecting an exact-version replacement wouldn't meaningfully raise the
	// bar, and would also break benign re-sync (re-fetching an unchanged
	// roster at the same version must still succeed).
	if cached := asMap(state["roster"]); cached != nil {
		if toInt(roster["version"]) < toInt(cached["version"]) {
			return nil, &NetworkError{"Refusing to apply an older roster version"}
		}
	} else if floor := toInt(state["min_roster_version"]); floor > 0 && toInt(roster["version"]) < floor {
		// No cached roster (fresh join, or right after Leave) used to skip
		// the rollback check entirely, letting a stale-but-validly-signed
		// roster back in — e.g. after Leave-and-rejoin, silently re-admitting
		// a member the owner had revoked. min_roster_version survives Leave
		// (see below) specifically to close that gap.
		return nil, &NetworkError{"Refusing to apply a roster older than this node's last known version"}
	}
	state["roster"] = roster
	selfKey := mstr(asMap(state["self"]), "node_key")
	isMember := false
	for _, m := range toList(roster["members"]) {
		if mstr(asMap(m), "node_key") == selfKey {
			isMember = true
			break
		}
	}
	state["joined_pending"] = !isMember
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// SetEnforcement toggles the membership firewall flag under stateMu. Callers
// previously did their own unlocked LoadState/mutate/SaveState here, racing
// against Approve/Revoke's locked read-modify-write and silently reverting a
// completed revocation if the two interleaved.
func SetEnforcement(path string, enabled bool) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) == RoleNone {
		return nil, &NetworkError{"Join or create a network first"}
	}
	state["enforcement"] = enabled
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// SetPrivateMode toggles the private-mode flag under stateMu, for the same
// reason SetEnforcement exists.
func SetPrivateMode(path string, enabled bool) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	if role(state) == RoleNone {
		return nil, &NetworkError{"Join or create a network first"}
	}
	state["private_mode"] = enabled
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// Leave resets this node to belonging to no network. The last-known roster
// version is preserved as min_roster_version so a subsequent re-join can't be
// tricked by a stale-but-validly-signed roster (see ApplySyncedRoster) — a
// version floor a fresh Join (no cached roster yet) would otherwise have no
// way to enforce.
func Leave(path string) (map[string]any, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	old := LoadState(path)
	floor := 0
	if cached := asMap(old["roster"]); cached != nil {
		floor = toInt(cached["version"])
	}
	if oldFloor := toInt(old["min_roster_version"]); oldFloor > floor {
		floor = oldFloor
	}
	state := map[string]any{"role": RoleNone}
	if floor > 0 {
		// network_id is kept alongside the floor (not just the floor alone) so
		// a later Join can tell whether it's rejoining *this* network (honor
		// the floor) or a different one (a fresh network legitimately starts
		// its roster at version 1 and must not be blocked by an unrelated
		// floor).
		state["min_roster_version"] = floor
		state["min_roster_network_id"] = old["network_id"]
	}
	if err := SaveState(path, state); err != nil {
		return nil, err
	}
	return state, nil
}

// -----------------------------------------------------------------------------
// Shared helpers
// -----------------------------------------------------------------------------

// MemberAddresses returns the Yggdrasil addresses of all current roster members.
func MemberAddresses(state map[string]any) []string {
	roster := asMap(state["roster"])
	out := []string{}
	for _, m := range toList(roster["members"]) {
		if addr := mstr(asMap(m), "ygg_address"); addr != "" {
			out = append(out, addr)
		}
	}
	return out
}

// Invite is the public payload a new device needs to request joining.
func Invite(state map[string]any) (map[string]any, error) {
	if role(state) != RoleOwner {
		return nil, &NetworkError{"Only an owner can generate invites"}
	}
	return map[string]any{
		"network_id":    state["network_id"],
		"owner_address": mstr(asMap(state["self"]), "ygg_address"),
		"fingerprint":   Fingerprint(mstr(state, "network_id")),
	}, nil
}

// PublicStatus is the non-sensitive membership status for the UI (never the key).
func PublicStatus(state map[string]any) map[string]any {
	r := role(state)
	roster := asMap(state["roster"])
	var fp any
	if id := mstr(state, "network_id"); id != "" {
		fp = Fingerprint(id)
	}
	out := map[string]any{
		"role":           r,
		"network_id":     state["network_id"],
		"fingerprint":    fp,
		"member_count":   len(toList(roster["members"])),
		"members":        orEmpty(roster["members"]),
		"roster_version": toInt(roster["version"]),
		"enforcement":    boolOr(state["enforcement"], false),
	}
	if r == RoleOwner {
		out["pending"] = orEmpty(state["pending"])
	}
	if r == RoleMember {
		out["owner_address"] = state["owner_address"]
		out["joined_pending"] = boolOr(state["joined_pending"], false)
	}
	return out
}

// FileExists reports whether a state file is present (used by callers to decide
// whether to read an existing commander-network.json).
func FileExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
