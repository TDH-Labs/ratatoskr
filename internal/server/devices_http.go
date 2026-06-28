package server

import (
	"encoding/json"
	"net/http"

	"github.com/tdhlabs/ratatoskr/internal/devices"
)

// handleDevicesList lists known devices, annotated with live reachability
// unless ?check=0.
func (s *Server) handleDevicesList(w http.ResponseWriter, r *http.Request) {
	check := r.URL.Query().Get("check") != "0"
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices.ListDevices(s.cfg.DevicesFile, check)})
}

// handleDevicesAdd adds a device to the book.
func (s *Server) handleDevicesAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		Notes   string `json:"notes"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	record, err := devices.AddDevice(s.cfg.DevicesFile, body.Name, body.Address, body.Notes)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"status": "device_added", "device": record})
}

// handleDevicesUpdate renames/re-notes a device.
func (s *Server) handleDevicesUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string  `json:"address"`
		Name    *string `json:"name"`
		Notes   *string `json:"notes"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.Address == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": `Missing "address"`})
		return
	}
	record, err := devices.UpdateDevice(s.cfg.DevicesFile, body.Address, body.Name, body.Notes)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "device_updated", "device": record})
}

// handleDevicesRemove removes a device by address.
func (s *Server) handleDevicesRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.Address == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": `Missing "address"`})
		return
	}
	removed, err := devices.RemoveDevice(s.cfg.DevicesFile, body.Address)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	status := "not_found"
	if removed {
		status = "device_removed"
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "removed": removed})
}

// handleDevicesHosts returns /etc/hosts-style entries (MagicDNS-lite).
func (s *Server) handleDevicesHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hosts": devices.HostsExport(s.cfg.DevicesFile, "ygg")})
}
