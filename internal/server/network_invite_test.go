package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// The combined network invite lets one QR/link drive both peering and
// network-membership join, instead of two separate manual steps.
func TestNetworkInviteIsCombined(t *testing.T) {
	srv := contractServer(t, "")

	// Become the owner first — invite is owner-only.
	code, body := call(t, srv, http.MethodPost, "/api/network/create", `{"name":"owner"}`, loopback, "")
	if code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%v)", code, body)
	}

	code, inv := call(t, srv, http.MethodGet, "/api/network/invite", "", loopback, "")
	if code != http.StatusOK {
		t.Fatalf("invite: want 200, got %d (%v)", code, inv)
	}

	if _, ok := inv["network_id"]; !ok {
		t.Error("invite missing network_id")
	}
	if _, ok := inv["owner_address"]; !ok {
		t.Error("invite missing owner_address")
	}
	peering, _ := inv["peering_string"].(string)
	if !strings.HasPrefix(peering, "tls://") {
		t.Errorf("peering_string = %q, want a tls:// URI", peering)
	}
	qr, _ := inv["qr_code"].(string)
	if !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Errorf("qr_code = %q, want a PNG data URI", qr)
	}
}

func TestNetworkInviteRequiresOwner(t *testing.T) {
	// No network at all yet — Invite() rejects role "none".
	srv := contractServer(t, "")
	code, body := call(t, srv, http.MethodGet, "/api/network/invite", "", loopback, "")
	if code != http.StatusBadRequest {
		t.Fatalf("invite with no network: want 400, got %d (%v)", code, body)
	}
}
