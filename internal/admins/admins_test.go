package admins

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func tmp(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "commander-admins.json")
}

// ports test_add_returns_token_once_and_stores_only_hash
func TestAddReturnsTokenOnceStoresOnlyHash(t *testing.T) {
	path := tmp(t)
	rec, token, err := AddDevice(path, "phone", "200:2222::2", DefaultTTLDays)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, "rk_") {
		t.Errorf("token %q should start with rk_", token)
	}
	if rec["bound_address"] != "200:2222::2" {
		t.Errorf("bound_address = %v", rec["bound_address"])
	}
	stored := adminList(LoadState(path))[0].(map[string]any)
	if _, ok := stored["token"]; ok {
		t.Error("plaintext token must not be stored")
	}
	if stored["token_sha256"] == token {
		t.Error("stored hash must not equal the plaintext token")
	}
}

// ports test_verify_accepts_bound_address_only
func TestVerifyAcceptsBoundAddressOnly(t *testing.T) {
	path := tmp(t)
	_, token, _ := AddDevice(path, "phone", "200:2222::2", DefaultTTLDays)
	if Verify(path, token, "200:2222::2") == nil {
		t.Error("verify from bound address should succeed")
	}
	if Verify(path, token, "200:3333::3") != nil {
		t.Error("verify from a different address should fail")
	}
}

// ports test_verify_rejects_wrong_and_empty_token
func TestVerifyRejectsWrongAndEmpty(t *testing.T) {
	path := tmp(t)
	AddDevice(path, "phone", "200:2222::2", DefaultTTLDays)
	if Verify(path, "rk_nope", "200:2222::2") != nil {
		t.Error("wrong token should fail")
	}
	if Verify(path, "", "200:2222::2") != nil {
		t.Error("empty token should fail")
	}
}

// ports test_claim_on_first_use_binds_then_enforces
func TestClaimOnFirstUseBindsThenEnforces(t *testing.T) {
	path := tmp(t)
	_, token, _ := AddDevice(path, "phone", "", DefaultTTLDays)
	if Verify(path, token, "200:4444::4") == nil {
		t.Fatal("first use should claim and succeed")
	}
	stored := adminList(LoadState(path))[0].(map[string]any)
	if stored["bound_address"] != "200:4444::4" {
		t.Errorf("token should be pinned to first address, got %v", stored["bound_address"])
	}
	if Verify(path, token, "200:5555::5") != nil {
		t.Error("once pinned, a different address must be rejected")
	}
}

// ports test_expired_token_rejected
func TestExpiredTokenRejected(t *testing.T) {
	path := tmp(t)
	_, token, _ := AddDevice(path, "phone", "200:2222::2", 0)
	state := LoadState(path)
	adminList(state)[0].(map[string]any)["expires"] = "2000-01-01T00:00:00+00:00"
	SaveState(path, state)
	if Verify(path, token, "200:2222::2") != nil {
		t.Error("expired token must be rejected")
	}
}

// ports test_revoke_is_immediate
func TestRevokeIsImmediate(t *testing.T) {
	path := tmp(t)
	rec, token, _ := AddDevice(path, "phone", "200:2222::2", DefaultTTLDays)
	if Verify(path, token, "200:2222::2") == nil {
		t.Fatal("token should verify before revoke")
	}
	if ok, _ := RevokeDevice(path, rec["id"].(string)); !ok {
		t.Fatal("revoke should report removed")
	}
	if Verify(path, token, "200:2222::2") != nil {
		t.Error("revoked token must not verify")
	}
	if ok, _ := RevokeDevice(path, rec["id"].(string)); ok {
		t.Error("revoking an absent device should report false")
	}
}

func TestClaimWindowExpired(t *testing.T) {
	path := tmp(t)
	_, token, _ := AddDevice(path, "phone", "", DefaultTTLDays)
	// Force the claim window into the past.
	state := LoadState(path)
	adminList(state)[0].(map[string]any)["claim_deadline"] = "2000-01-01T00:00:00+00:00"
	SaveState(path, state)
	if Verify(path, token, "200:4444::4") != nil {
		t.Error("claim after the window must be rejected")
	}
}

// TestAddDeviceSurfacesEntropyFailure is a regression test for a pen-test
// finding: rand.Read's returned error was discarded (for both the token
// itself and randHex's salt/id), so an entropy-source failure would silently
// yield a predictable all-zero token/salt instead of surfacing an error.
func TestAddDeviceSurfacesEntropyFailure(t *testing.T) {
	orig := randRead
	t.Cleanup(func() { randRead = orig })

	randRead = func(b []byte) (int, error) {
		return 0, errors.New("entropy source unavailable")
	}
	if _, _, err := AddDevice(tmp(t), "phone", "", DefaultTTLDays); err == nil {
		t.Error("AddDevice should surface a rand.Read failure, not silently zero-fill")
	}

	// randHex's own error path (reached once the token itself succeeds but a
	// later randHex call — the salt or id — fails).
	calls := 0
	randRead = func(b []byte) (int, error) {
		calls++
		if calls == 1 {
			return len(b), nil // token succeeds
		}
		return 0, errors.New("entropy source unavailable")
	}
	if _, _, err := AddDevice(tmp(t), "phone", "", DefaultTTLDays); err == nil {
		t.Error("AddDevice should surface a randHex (salt) failure")
	}
}
