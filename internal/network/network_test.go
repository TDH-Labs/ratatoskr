package network

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type rosterFixture struct {
	SeedHex   string         `json:"seed_hex"`
	NetworkID string         `json:"network_id"`
	Body      map[string]any `json:"body"`
	Canonical string         `json:"canonical"`
	Signature string         `json:"signature"`
}

func loadFixture(t *testing.T) rosterFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "roster_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f rosterFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestCanonicalMatchesFixture: Go's canonical encoding of the Python-built body
// is byte-identical to what Python signed.
func TestCanonicalMatchesFixture(t *testing.T) {
	f := loadFixture(t)
	got, err := canonical(f.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != f.Canonical {
		t.Errorf("canonical mismatch:\n got  %s\n want %s", got, f.Canonical)
	}
}

// TestPythonSignatureVerifiesInGo: a roster signed by the Python backend
// verifies under Go's VerifyRoster.
func TestPythonSignatureVerifiesInGo(t *testing.T) {
	f := loadFixture(t)
	roster := map[string]any{"signature": f.Signature}
	for k, v := range f.Body {
		roster[k] = v
	}
	if !VerifyRoster(roster, f.NetworkID) {
		t.Error("Python-signed roster failed to verify in Go")
	}
	// Tamper detection: flipping a member field must invalidate it.
	roster["version"] = float64(999)
	if VerifyRoster(roster, f.NetworkID) {
		t.Error("tampered roster verified — signature not actually checked")
	}
}

// TestGoSignatureMatchesPython: signing the same body+key in Go yields the exact
// same signature bytes (ed25519 is deterministic, RFC 8032), which proves a
// Go-signed roster would verify in Python.
func TestGoSignatureMatchesPython(t *testing.T) {
	f := loadFixture(t)
	signed, err := SignRoster(f.Body, f.SeedHex)
	if err != nil {
		t.Fatal(err)
	}
	if signed["signature"] != f.Signature {
		t.Errorf("Go signature != Python signature:\n go     %v\n python %s", signed["signature"], f.Signature)
	}
}

// TestReadsExistingCommanderNetwork: load a state file written by the Python
// backend, and verify its cached roster against the pinned network id.
func TestReadsExistingCommanderNetwork(t *testing.T) {
	state := LoadState(filepath.Join("testdata", "commander-network.json"))
	if role(state) != RoleOwner {
		t.Fatalf("role = %v, want owner", state["role"])
	}
	if !VerifyRoster(asMap(state["roster"]), mstr(state, "network_id")) {
		t.Error("roster in commander-network.json did not verify")
	}
	addrs := MemberAddresses(state)
	if len(addrs) != 2 || addrs[0] != "200:1111::1" || addrs[1] != "201:2222::2" {
		t.Errorf("member addresses = %v", addrs)
	}
}

// --- state machine ---

func tmpState(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "commander-network.json")
}

func TestCreateApproveRevokeLifecycle(t *testing.T) {
	path := tmpState(t)

	state, err := CreateNetwork(path, "Owner", "200:aaaa::1", "ownerkey")
	if err != nil {
		t.Fatal(err)
	}
	nid := mstr(state, "network_id")
	if !VerifyRoster(asMap(state["roster"]), nid) {
		t.Fatal("freshly created roster did not verify")
	}
	if v := toInt(asMap(state["roster"])["version"]); v != 1 {
		t.Errorf("initial version = %d, want 1", v)
	}

	// Can't create twice.
	if _, err := CreateNetwork(path, "Owner", "200:aaaa::1", "ownerkey"); err == nil {
		t.Error("second CreateNetwork should fail")
	}

	// Join request → approve.
	if _, err := AddJoinRequest(path, "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	state, err = Approve(path, "phonekey")
	if err != nil {
		t.Fatal(err)
	}
	if len(members(state)) != 2 {
		t.Fatalf("want 2 members after approve, got %d", len(members(state)))
	}
	if v := toInt(asMap(state["roster"])["version"]); v != 2 {
		t.Errorf("version after approve = %d, want 2", v)
	}
	if !VerifyRoster(asMap(state["roster"]), nid) {
		t.Error("roster after approve did not verify")
	}

	// Owner cannot revoke itself.
	if _, err := Revoke(path, "ownerkey"); err == nil {
		t.Error("owner self-revoke should fail")
	}
	// Revoke the member.
	state, err = Revoke(path, "phonekey")
	if err != nil {
		t.Fatal(err)
	}
	if len(members(state)) != 1 {
		t.Errorf("want 1 member after revoke, got %d", len(members(state)))
	}
	if v := toInt(asMap(state["roster"])["version"]); v != 3 {
		t.Errorf("version after revoke = %d, want 3", v)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	ownerPath := tmpState(t)
	owner, err := CreateNetwork(ownerPath, "Owner", "200:aaaa::1", "ownerkey")
	if err != nil {
		t.Fatal(err)
	}
	exp, err := ExportKey(ownerPath, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}

	// Wrong passphrase must fail cleanly, not garbage-decrypt.
	coPathWrong := tmpState(t)
	if _, err := ImportKey(coPathWrong, mstr(exp, "encrypted_privkey"), "wrong passphrase", mstr(exp, "salt"), "Co", "202:cccc::3", "cokey", asMap(exp["roster"])); err == nil {
		t.Error("ImportKey with the wrong passphrase should fail")
	}

	// Import on a fresh node → same network id, owner role.
	coPath := tmpState(t)
	co, err := ImportKey(coPath, mstr(exp, "encrypted_privkey"), "correct horse battery staple", mstr(exp, "salt"), "Co", "202:cccc::3", "cokey", asMap(exp["roster"]))
	if err != nil {
		t.Fatal(err)
	}
	if mstr(co, "network_id") != mstr(owner, "network_id") {
		t.Error("imported network id != owner network id")
	}
	if role(co) != RoleOwner {
		t.Error("import should yield owner role")
	}
	if !VerifyRoster(asMap(co["roster"]), mstr(co, "network_id")) {
		t.Error("co-owner roster did not verify")
	}
}

func TestMemberJoinAndSync(t *testing.T) {
	// Owner builds a roster including the member.
	ownerPath := tmpState(t)
	if _, err := CreateNetwork(ownerPath, "Owner", "200:aaaa::1", "ownerkey"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddJoinRequest(ownerPath, "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	owner, err := Approve(ownerPath, "phonekey")
	if err != nil {
		t.Fatal(err)
	}
	nid := mstr(owner, "network_id")
	roster := asMap(owner["roster"])

	// Member pins the network and syncs the signed roster.
	memPath := tmpState(t)
	if _, err := Join(memPath, nid, "200:aaaa::1", "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	mem, err := ApplySyncedRoster(memPath, roster)
	if err != nil {
		t.Fatal(err)
	}
	if boolOr(mem["joined_pending"], true) {
		t.Error("member is in the roster; joined_pending should be false")
	}

	// A forged roster (signed by a different key) must be rejected.
	forgedPath := tmpState(t)
	forged, _ := CreateNetwork(forgedPath, "Evil", "200:dead::1", "evilkey")
	if _, err := ApplySyncedRoster(memPath, asMap(forged["roster"])); err == nil {
		t.Error("roster signed by a different network key should be rejected")
	}
}

// TestLeaveThenRejoinBelowFloorRejected is a regression test for a pen-test
// finding: ApplySyncedRoster's rollback check was skipped entirely whenever
// there was no cached roster (a fresh Join, or right after Leave) — so a
// stale-but-validly-signed roster could be replayed straight after a
// Leave+rejoin, silently re-admitting a member the owner had since revoked.
func TestLeaveThenRejoinBelowFloorRejected(t *testing.T) {
	ownerPath := tmpState(t)
	initialOwner, err := CreateNetwork(ownerPath, "Owner", "200:aaaa::1", "ownerkey") // v1, no member yet
	if err != nil {
		t.Fatal(err)
	}
	nid := mstr(initialOwner, "network_id")
	veryStaleRoster := asMap(initialOwner["roster"])

	if _, err := AddJoinRequest(ownerPath, "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	owner, err := Approve(ownerPath, "phonekey") // v2, member included
	if err != nil {
		t.Fatal(err)
	}
	rosterV2 := asMap(owner["roster"])

	memPath := tmpState(t)
	if _, err := Join(memPath, nid, "200:aaaa::1", "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySyncedRoster(memPath, rosterV2); err != nil {
		t.Fatal(err)
	}

	if _, err := Leave(memPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Join(memPath, nid, "200:aaaa::1", "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}

	// A replay of the pre-approval roster (v1, doesn't even list this member)
	// must be rejected on this fresh Join — even though there's no cached
	// roster yet to compare against directly; the preserved floor catches it.
	if _, err := ApplySyncedRoster(memPath, veryStaleRoster); err == nil {
		t.Error("stale roster below the preserved floor should be rejected after Leave+rejoin")
	}
	// The legitimate current roster still applies fine.
	if _, err := ApplySyncedRoster(memPath, rosterV2); err != nil {
		t.Errorf("current roster should still apply: %v", err)
	}
}

// TestSameVersionRosterStillApplies is a regression guard: keeping strict <
// (not <=) means re-syncing an unchanged roster at the same version — the
// normal "nothing changed" poll outcome — must still succeed.
func TestSameVersionRosterStillApplies(t *testing.T) {
	ownerPath := tmpState(t)
	if _, err := CreateNetwork(ownerPath, "Owner", "200:aaaa::1", "ownerkey"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddJoinRequest(ownerPath, "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	owner, err := Approve(ownerPath, "phonekey")
	if err != nil {
		t.Fatal(err)
	}
	nid := mstr(owner, "network_id")
	roster := asMap(owner["roster"])

	memPath := tmpState(t)
	if _, err := Join(memPath, nid, "200:aaaa::1", "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySyncedRoster(memPath, roster); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySyncedRoster(memPath, roster); err != nil {
		t.Errorf("re-applying the same roster/version should succeed, got: %v", err)
	}
}

// TestImportKeyContinuesVersionChain is a regression test for a pen-test
// finding: ImportKey never seeded state["roster"] before re-signing, so a
// co-owner's re-signed roster always restarted at version 1 regardless of the
// imported roster's real version — which every existing member would then
// reject as older than what they'd already cached.
func TestImportKeyContinuesVersionChain(t *testing.T) {
	ownerPath := tmpState(t)
	if _, err := CreateNetwork(ownerPath, "Owner", "200:aaaa::1", "ownerkey"); err != nil { // v1
		t.Fatal(err)
	}
	if _, err := AddJoinRequest(ownerPath, "Phone", "201:bbbb::2", "phonekey"); err != nil {
		t.Fatal(err)
	}
	if _, err := Approve(ownerPath, "phonekey"); err != nil { // v2
		t.Fatal(err)
	}
	exp, err := ExportKey(ownerPath, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}

	coPath := tmpState(t)
	co, err := ImportKey(coPath, mstr(exp, "encrypted_privkey"), "correct horse battery staple", mstr(exp, "salt"), "Co", "202:cccc::3", "cokey", asMap(exp["roster"]))
	if err != nil {
		t.Fatal(err)
	}
	if v := toInt(asMap(co["roster"])["version"]); v != 3 {
		t.Errorf("imported+re-signed version = %d, want 3 (continuing from imported v2, not resetting to 1)", v)
	}
}

// TestAddJoinRequestCapped is a regression test for a pen-test finding:
// POST /api/network/join-request is unauthenticated + mesh-reachable, and
// AddJoinRequest had no cap on the pending list, so it could grow unbounded.
func TestAddJoinRequestCapped(t *testing.T) {
	path := tmpState(t)
	if _, err := CreateNetwork(path, "Owner", "200:aaaa::1", "ownerkey"); err != nil {
		t.Fatal(err)
	}
	// A distinct address per request: dedup is on ygg_address as well as
	// node_key (one mesh identity holds one slot), so filling the cap takes
	// that many distinct identities — which is the point of the address bind.
	for i := 0; i < maxPendingRequests; i++ {
		nodeKey := "pending-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
		if _, err := AddJoinRequest(path, "dev", fmt.Sprintf("200::%d", i+2), nodeKey); err != nil {
			t.Fatalf("AddJoinRequest(%d): %v", i, err)
		}
	}
	if _, err := AddJoinRequest(path, "dev", "200::ffff", "one-too-many"); err == nil {
		t.Error("AddJoinRequest past the cap should be refused")
	}
	state := LoadState(path)
	if got := len(toList(state["pending"])); got != maxPendingRequests {
		t.Errorf("pending count = %d, want %d (capped)", got, maxPendingRequests)
	}
}

// TestAddJoinRequestPrunesStale is a regression test for the same finding:
// a request nobody ever approved/denied stayed in the pending list forever.
func TestAddJoinRequestPrunesStale(t *testing.T) {
	path := tmpState(t)
	state, err := CreateNetwork(path, "Owner", "200:aaaa::1", "ownerkey")
	if err != nil {
		t.Fatal(err)
	}
	stale := time.Now().UTC().Add(-pendingTTL - time.Hour).Format("2006-01-02T15:04:05-07:00")
	state["pending"] = []any{
		map[string]any{"name": "old", "ygg_address": "200::9", "node_key": "stalekey", "requested": stale},
	}
	if err := SaveState(path, state); err != nil {
		t.Fatal(err)
	}

	if _, err := AddJoinRequest(path, "new", "200::3", "freshkey"); err != nil {
		t.Fatal(err)
	}
	final := LoadState(path)
	pending := toList(final["pending"])
	if len(pending) != 1 {
		t.Fatalf("pending = %v, want 1 entry (stale one pruned)", pending)
	}
	if mstr(asMap(pending[0]), "node_key") != "freshkey" {
		t.Errorf("survivor = %v, want freshkey", pending[0])
	}
}

func TestFingerprint(t *testing.T) {
	if got := Fingerprint("ABCDEF0123456789AA"); got != "abcd:ef01:2345:6789" {
		t.Errorf("Fingerprint = %q", got)
	}
}
