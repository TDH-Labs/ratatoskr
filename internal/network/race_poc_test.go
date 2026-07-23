package network

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// TestConcurrentApproveRace is a regression test for a pen-test finding:
// concurrent Approve calls for different pending devices did an unlocked
// Load-mutate-Save cycle, so two approvals racing could each read the same
// pending list and one's write would silently clobber the other's — the API
// returns 200 "approved" for a device that never actually lands in the
// roster. stateMu now serializes it — every concurrent approval must land.
func TestConcurrentApproveRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network.json")
	if _, err := CreateNetwork(path, "owner", "200::1", "ownerkey"); err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}

	const n = 20
	for i := 0; i < n; i++ {
		nodeKey := "pending-" + string(rune('a'+i))
		// One address per device: AddJoinRequest dedups on ygg_address as well
		// as node_key, so reusing one address would collapse all n into one.
		if _, err := AddJoinRequest(path, "dev", fmt.Sprintf("200::%d", i+2), nodeKey); err != nil {
			t.Fatalf("AddJoinRequest(%d): %v", i, err)
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		nodeKey := "pending-" + string(rune('a'+i))
		wg.Add(1)
		go func(nodeKey string) {
			defer wg.Done()
			if _, err := Approve(path, nodeKey); err != nil {
				t.Errorf("Approve(%s): %v", nodeKey, err)
			}
		}(nodeKey)
	}
	wg.Wait()

	final := LoadState(path)
	// owner + n approved members
	got := len(members(final))
	if got != n+1 {
		t.Errorf("lost update: expected %d members after %d concurrent approvals, got %d", n+1, n, got)
	}
	if pending := toList(final["pending"]); len(pending) != 0 {
		t.Errorf("expected empty pending list, got %d entries still pending", len(pending))
	}
}

// TestSetEnforcementPrivateModeDoNotRaceApprove is a regression test for a
// pen-test finding: handleNetworkEnforcement/handleNetworkPrivateMode did
// their own unlocked Load-mutate-Save outside stateMu, so a concurrent
// Approve/Revoke (locked) could commit between their load and save — the
// handler's save would then overwrite with a stale members/roster snapshot,
// silently reverting the approval or revocation. SetEnforcement/SetPrivateMode
// now go through stateMu like Approve/Revoke, so none of these should be able
// to clobber each other.
func TestSetEnforcementPrivateModeDoNotRaceApprove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network.json")
	if _, err := CreateNetwork(path, "owner", "200::1", "ownerkey"); err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}

	const n = 20
	for i := 0; i < n; i++ {
		nodeKey := "pending-" + string(rune('a'+i))
		// One address per device: AddJoinRequest dedups on ygg_address as well
		// as node_key, so reusing one address would collapse all n into one.
		if _, err := AddJoinRequest(path, "dev", fmt.Sprintf("200::%d", i+2), nodeKey); err != nil {
			t.Fatalf("AddJoinRequest(%d): %v", i, err)
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		nodeKey := "pending-" + string(rune('a'+i))
		wg.Add(1)
		go func(nodeKey string) {
			defer wg.Done()
			if _, err := Approve(path, nodeKey); err != nil {
				t.Errorf("Approve(%s): %v", nodeKey, err)
			}
		}(nodeKey)
	}
	// Concurrently hammer the two flags every Approve above used to race against.
	for i := 0; i < n; i++ {
		enabled := i%2 == 0
		wg.Add(2)
		go func(enabled bool) {
			defer wg.Done()
			if _, err := SetEnforcement(path, enabled); err != nil {
				t.Errorf("SetEnforcement(%v): %v", enabled, err)
			}
		}(enabled)
		go func(enabled bool) {
			defer wg.Done()
			if _, err := SetPrivateMode(path, enabled); err != nil {
				t.Errorf("SetPrivateMode(%v): %v", enabled, err)
			}
		}(enabled)
	}
	wg.Wait()

	final := LoadState(path)
	if role(final) != RoleOwner {
		t.Fatalf("state corrupted or lost: role = %v, want owner", final["role"])
	}
	if got := len(members(final)); got != n+1 {
		t.Errorf("lost update: expected %d members after %d concurrent approvals racing enforcement/private-mode toggles, got %d", n+1, n, got)
	}
	if pending := toList(final["pending"]); len(pending) != 0 {
		t.Errorf("expected empty pending list, got %d entries still pending", len(pending))
	}
	// enforcement/private_mode just need to be a valid bool (whichever
	// goroutine wrote last) — proof the file wasn't torn, not a specific value.
	if _, ok := final["enforcement"].(bool); !ok {
		t.Errorf("enforcement = %v (%T), want a bool", final["enforcement"], final["enforcement"])
	}
	if _, ok := final["private_mode"].(bool); !ok {
		t.Errorf("private_mode = %v (%T), want a bool", final["private_mode"], final["private_mode"])
	}
}
