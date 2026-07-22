package admins

import (
	"path/filepath"
	"sync"
	"testing"
)

// TestClaimOnFirstUseRace is a regression test for a pen-test finding: an
// unbound (unclaimed) admin token could previously be claimed by multiple
// distinct source addresses concurrently, because Verify's Load-mutate-Save
// cycle had no lock. stateMu now serializes it — exactly one concurrent
// claimant should win. Run with -race to also confirm no data race remains.
func TestClaimOnFirstUseRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admins.json")
	_, token, err := AddDevice(path, "race-poc", "", 90) // "" boundAddress => unbound, claim-on-first-use
	if err != nil {
		t.Fatalf("AddDevice: %v", err)
	}

	const attackers = 50
	addrs := make([]string, attackers)
	for i := range addrs {
		addrs[i] = "0200::" + string(rune('a'+i))
	}

	var wg sync.WaitGroup
	results := make([]bool, attackers)
	for i, addr := range addrs {
		wg.Add(1)
		go func(i int, addr string) {
			defer wg.Done()
			rec := Verify(path, token, addr)
			results[i] = rec != nil
		}(i, addr)
	}
	wg.Wait()

	successCount := 0
	for _, ok := range results {
		if ok {
			successCount++
		}
	}
	t.Logf("unbound token successfully claimed by %d/%d concurrent distinct source addresses", successCount, attackers)
	if successCount != 1 {
		t.Errorf("claim-on-first-use should admit exactly 1 concurrent claimant, got %d", successCount)
	}
}
