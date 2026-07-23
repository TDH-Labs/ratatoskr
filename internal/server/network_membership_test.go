package server_test

import (
	"net/http"
	"testing"
)

// TestNetworkStatusHidesMembershipFromStrangers is a regression test for a
// second-pass pen-test finding: gating GET /api/network/roster was bypassable
// via its sibling GET /api/network, which returned the same member objects
// (name, ygg_address, node_key) inside PublicStatus to any anonymous caller —
// silently defeating the roster gate. The non-sensitive fields must survive so
// the UI and join flow still work for a stranger.
func TestNetworkStatusHidesMembershipFromStrangers(t *testing.T) {
	srv := contractServer(t, "")

	if code, body := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"owner"}`, loopback, ""); code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%v)", code, body)
	}

	for _, caller := range []string{meshB, lan} {
		code, body := call(t, srv, http.MethodGet, "/api/network", "", caller, "")
		if code != http.StatusOK {
			t.Fatalf("status from %s: want 200, got %d (%v)", caller, code, body)
		}
		for _, leaked := range []string{"members", "pending", "owner_address"} {
			if _, ok := body[leaked]; ok {
				t.Errorf("status from %s leaked %q: %v", caller, leaked, body)
			}
		}
		if _, ok := body["member_count"]; !ok {
			t.Errorf("status from %s dropped non-sensitive member_count: %v", caller, body)
		}
	}

	// Loopback (the operator at the node) still sees the full picture.
	code, body := call(t, srv, http.MethodGet, "/api/network", "", loopback, "")
	if code != http.StatusOK {
		t.Fatalf("status from loopback: want 200, got %d (%v)", code, body)
	}
	if _, ok := body["members"]; !ok {
		t.Errorf("loopback status is missing members: %v", body)
	}
}

// TestNetworkRosterGatedOnMembership is a regression test for a pen-test
// finding: GET /api/network/roster was fully unauthenticated, disclosing
// every member's name/address/node_key to any caller reachable on the port.
// The fix gates on mesh-address membership (self-certifying, unspoofable)
// rather than a bearer token, since a fresh member has no side channel to
// receive one before its first sync.
func TestNetworkRosterGatedOnMembership(t *testing.T) {
	srv := contractServer(t, "")

	// Owner (self identity fixed at 200:1111::1 by contractServer's mock socket).
	if code, body := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"owner"}`, loopback, ""); code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%v)", code, body)
	}

	// A non-member on the mesh, and a non-mesh LAN caller, must both be refused.
	if code, body := call(t, srv, http.MethodGet, "/api/network/roster", "", meshB, ""); code != http.StatusForbidden {
		t.Fatalf("roster from non-member mesh address: want 403, got %d (%v)", code, body)
	}
	if code, body := call(t, srv, http.MethodGet, "/api/network/roster", "", lan, ""); code != http.StatusForbidden {
		t.Fatalf("roster from LAN: want 403, got %d (%v)", code, body)
	}
	// The owner itself, reading over loopback, always works.
	if code, body := call(t, srv, http.MethodGet, "/api/network/roster", "", loopback, ""); code != http.StatusOK {
		t.Fatalf("roster from loopback: want 200, got %d (%v)", code, body)
	}

	// meshA requests to join, owner approves — meshA is now a member.
	nodeKey := "meshakey"
	if code, body := call(t, srv, http.MethodPost, "/api/network/join-request",
		`{"name":"phone","ygg_address":"200:2222::2","node_key":"`+nodeKey+`"}`, meshA, ""); code != http.StatusOK {
		t.Fatalf("join-request: want 200, got %d (%v)", code, body)
	}
	if code, body := call(t, srv, http.MethodPost, "/api/network/approve", `{"node_key":"`+nodeKey+`"}`, loopback, ""); code != http.StatusOK {
		t.Fatalf("approve: want 200, got %d (%v)", code, body)
	}

	// Now meshA (the freshly-approved member) can fetch the roster — no token,
	// no prior sync needed; its address alone (already in the just-signed
	// roster) is the credential.
	code, roster := call(t, srv, http.MethodGet, "/api/network/roster", "", meshA, "")
	if code != http.StatusOK {
		t.Fatalf("roster from newly-approved member: want 200, got %d (%v)", code, roster)
	}
	if _, ok := roster["members"]; !ok {
		t.Errorf("roster response missing members: %v", roster)
	}

	// meshB is still not a member and still refused.
	if code, body := call(t, srv, http.MethodGet, "/api/network/roster", "", meshB, ""); code != http.StatusForbidden {
		t.Fatalf("roster from still-non-member: want 403, got %d (%v)", code, body)
	}

	// Revoke meshA — its address must immediately stop working, with no
	// separate token/state to clean up (it just falls out of the roster).
	if code, body := call(t, srv, http.MethodPost, "/api/network/revoke", `{"node_key":"`+nodeKey+`"}`, loopback, ""); code != http.StatusOK {
		t.Fatalf("revoke: want 200, got %d (%v)", code, body)
	}
	if code, body := call(t, srv, http.MethodGet, "/api/network/roster", "", meshA, ""); code != http.StatusForbidden {
		t.Fatalf("roster from revoked former member: want 403, got %d (%v)", code, body)
	}
}
