package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/admins"
	"github.com/tdhlabs/ratatoskr/internal/devices"
)

// handleAdminList lists paired admin devices (never returns tokens). Loopback-only.
func (s *Server) handleAdminList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"devices": admins.ListDevices(s.cfg.AdminsStateFile)})
}

// handleAdminAdd authorizes a new remote-admin device and returns the token once.
// Loopback-only.
func (s *Server) handleAdminAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	address := body.Address
	if address != "" && !devices.IsYggAddress(address) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "address must be a Yggdrasil address (0200::/7)"})
		return
	}
	name := body.Name
	if name == "" {
		name = "device"
	}

	record, token, err := admins.AddDevice(s.cfg.AdminsStateFile, name, address, admins.DefaultTTLDays)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	// Pairing payload: where to reach this node over the mesh + the token. A
	// device scans/imports this QR to auto-fill "Connect to a node" (base_url +
	// token), instead of typing the credential by hand.
	yggAddr, _, _ := s.selfIdentity() // best-effort; overlay address is informational
	baseURL := ""
	if yggAddr != "" {
		baseURL = "http://[" + yggAddr + "]:" + itoa(s.commanderPort())
	}
	var pairingQR any
	if baseURL != "" {
		pairing, _ := json.Marshal(map[string]string{"base_url": baseURL, "token": token})
		pairingQR = qrDataURI(string(pairing))
	}

	admins.Audit(s.cfg.AuditFile, "admin_device_added", remoteIP(r), record["id"])
	writeJSON(w, http.StatusCreated, map[string]any{
		"device":     record,
		"token":      token,
		"base_url":   baseURL,
		"pairing_qr": pairingQR,
		"note":       "Store this token now; it will not be shown again.",
	})
}

// handleAdminRevoke revokes a paired admin device by id. Loopback-only.
func (s *Server) handleAdminRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	removed, err := admins.RevokeDevice(s.cfg.AdminsStateFile, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if !removed {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "No such device"})
		return
	}
	admins.Audit(s.cfg.AuditFile, "admin_device_revoked", remoteIP(r), id)
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked", "id": id})
}
