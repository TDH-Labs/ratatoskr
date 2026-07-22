package network

import (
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
		if _, err := AddJoinRequest(path, "dev", "200::2", nodeKey); err != nil {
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
