package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/tdhlabs/ratatoskr/internal/firewall"
	"github.com/tdhlabs/ratatoskr/internal/network"
	"github.com/tdhlabs/ratatoskr/internal/yggconf"
)

func (s *Server) netStatusJSON(w http.ResponseWriter, code int) {
	writeJSON(w, code, network.PublicStatus(network.LoadState(s.cfg.NetworkStateFile)))
}

// handleNetworkInvite returns the owner's combined invite payload: everything
// a new device needs in one QR/link — the peering string to get onto the
// underlay mesh, plus the network_id/owner_address to request membership.
// Scanning one code (or opening one link) can drive both steps instead of the
// two separate manual ones (Peers → Share Invite, then Network → paste IDs).
// requireAdmin.
func (s *Server) handleNetworkInvite(w http.ResponseWriter, r *http.Request) {
	inv, err := network.Invite(network.LoadState(s.cfg.NetworkStateFile))
	if err != nil {
		netError(w, err)
		return
	}

	peering, _, _, note := s.peeringInfo()
	inv["peering_string"] = peering
	if note != nil {
		inv["note"] = note
	}

	combined, _ := json.Marshal(map[string]any{
		"network_id":     inv["network_id"],
		"owner_address":  inv["owner_address"],
		"peering_string": peering,
	})
	inv["qr_code"] = qrDataURI(string(combined))

	writeJSON(w, http.StatusOK, inv)
}

// handleNetworkJoin pins a network from an invite and asks the owner to join,
// over the mesh. requireAdmin.
func (s *Server) handleNetworkJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		NetworkID    string `json:"network_id"`
		OwnerAddress string `json:"owner_address"`
		Name         string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.NetworkID == "" || body.OwnerAddress == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "network_id and owner_address are required"})
		return
	}
	address, key, err := s.selfIdentity()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Could not read node identity: " + err.Error()})
		return
	}
	name := body.Name
	if name == "" {
		name = "device"
	}
	if _, err := network.Join(s.cfg.NetworkStateFile, body.NetworkID, body.OwnerAddress, name, address, key); err != nil {
		netError(w, err)
		return
	}

	// Send the join request to the owner over the mesh.
	payload, _ := json.Marshal(map[string]any{"name": name, "ygg_address": address, "node_key": key})
	resp, err := s.postJoinRequest(body.OwnerAddress, payload)
	if err != nil || resp.StatusCode >= 400 {
		warn := "owner returned an error"
		if err != nil {
			warn = err.Error()
		}
		if resp != nil {
			resp.Body.Close()
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status": "pinned", "warning": "Could not reach owner to request join: " + warn,
		})
		return
	}
	resp.Body.Close()
	writeJSON(w, http.StatusOK, withStatus("requested", network.PublicStatus(network.LoadState(s.cfg.NetworkStateFile))))
}

// postJoinRequest delivers a join request to the owner, trying the dedicated
// join listener first and falling back to the management port.
//
// The fallback is what makes this a rolling upgrade rather than a flag day: an
// owner still running a build with no second listener only accepts join-request
// on the management port, and — since that older build's firewall also still
// opens the management port — that path keeps working until it's upgraded. Once
// both ends are current, the join port is the one that survives enforcement.
func (s *Server) postJoinRequest(ownerAddress string, payload []byte) (*http.Response, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	ports := []int{s.joinPort(), s.commanderPort()}

	var lastErr error
	for _, port := range ports {
		url := fmt.Sprintf("http://[%s]:%d/api/network/join-request", ownerAddress, port)
		resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
		if err != nil {
			lastErr = err
			continue // port closed / unreachable — try the next
		}
		// A 404 means we reached *a* listener that doesn't serve this route
		// (e.g. some other service on the join port); keep looking.
		if resp.StatusCode == http.StatusNotFound && port != ports[len(ports)-1] {
			resp.Body.Close()
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}

// handleNetworkRoster serves the signed roster for members to sync. Gated on
// membership rather than a bearer token: a fresh member has no side channel
// to receive a token before its first sync, but Yggdrasil addresses are
// self-certifying (unspoofable over an established connection — the same
// assumption requireAdmin's mesh check relies on), so "the caller's mesh
// source address is already a member" is a sound, bootstrap-free gate. A
// revoked member's address drops out of the roster the instant Revoke
// re-signs it, so this is self-invalidating too.
func (s *Server) handleNetworkRoster(w http.ResponseWriter, r *http.Request) {
	state := network.LoadState(s.cfg.NetworkStateFile)
	if !isLoopback(remoteIP(r)) && !isMemberAddress(state, remoteIP(r)) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "This action requires network membership"})
		return
	}
	roster, _ := state["roster"].(map[string]any)
	if roster == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "No roster available"})
		return
	}
	writeJSON(w, http.StatusOK, roster)
}

// isMemberAddress reports whether addr is a current roster member's ygg_address.
func isMemberAddress(state map[string]any, addr string) bool {
	for _, a := range network.MemberAddresses(state) {
		if a == addr {
			return true
		}
	}
	return false
}

func (s *Server) handleNetworkApprove(w http.ResponseWriter, r *http.Request) {
	s.networkMutate(w, r, func(nodeKey string) error {
		state, err := network.Approve(s.cfg.NetworkStateFile, nodeKey)
		if err != nil {
			return err
		}
		return s.reapplyEnforcement(state)
	})
}

func (s *Server) handleNetworkDeny(w http.ResponseWriter, r *http.Request) {
	s.networkMutate(w, r, func(nodeKey string) error {
		_, err := network.Deny(s.cfg.NetworkStateFile, nodeKey)
		return err
	})
}

func (s *Server) handleNetworkRevoke(w http.ResponseWriter, r *http.Request) {
	s.networkMutate(w, r, func(nodeKey string) error {
		state, err := network.Revoke(s.cfg.NetworkStateFile, nodeKey)
		if err != nil {
			return err
		}
		return s.reapplyEnforcement(state)
	})
}

// networkMutate handles the {node_key} -> op -> public_status pattern shared by
// approve/deny/revoke. A network.NetworkError maps to 400; anything else to 500.
func (s *Server) networkMutate(w http.ResponseWriter, r *http.Request, op func(nodeKey string) error) {
	var body struct {
		NodeKey string `json:"node_key"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if err := op(body.NodeKey); err != nil {
		var ne *network.NetworkError
		if errors.As(err, &ne) {
			netError(w, err)
		} else {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		return
	}
	s.netStatusJSON(w, http.StatusOK)
}

// handleNetworkSync pulls the signed roster from the owner and applies it.
// requireAdmin.
func (s *Server) handleNetworkSync(w http.ResponseWriter, r *http.Request) {
	state := network.LoadState(s.cfg.NetworkStateFile)
	if network.PublicStatus(state)["role"] != network.RoleMember {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Only members sync"})
		return
	}
	ownerAddress, _ := state["owner_address"].(string)
	url := fmt.Sprintf("http://[%s]:%d/api/network/roster", ownerAddress, s.commanderPort())
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "Could not reach owner"})
		return
	}
	defer resp.Body.Close()
	var roster map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&roster); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "Could not reach owner"})
		return
	}
	if _, err := network.ApplySyncedRoster(s.cfg.NetworkStateFile, roster); err != nil {
		netError(w, err)
		return
	}
	s.reapplyEnforcement(network.LoadState(s.cfg.NetworkStateFile))
	s.netStatusJSON(w, http.StatusOK)
}

// handleNetworkPrivateMode toggles private-network mode (config-level peering
// lock). requireAdmin.
func (s *Server) handleNetworkPrivateMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	state := network.LoadState(s.cfg.NetworkStateFile)
	if network.PublicStatus(state)["role"] == network.RoleNone {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Join or create a network first"})
		return
	}
	memberKeys := []string{}
	if roster, ok := state["roster"].(map[string]any); ok {
		if members, ok := roster["members"].([]any); ok {
			for _, m := range members {
				if mm, ok := m.(map[string]any); ok {
					if k, _ := mm["node_key"].(string); k != "" {
						memberKeys = append(memberKeys, k)
					}
				}
			}
		}
	}
	if !s.applyPrivateMode(body.Enabled, memberKeys) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Could not update node config"})
		return
	}
	if _, err := network.SetPrivateMode(s.cfg.NetworkStateFile, body.Enabled); err != nil {
		netError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "private_mode_updated", "enabled": body.Enabled,
		"note": "Applies on node restart; membership firewall is immediate.",
	})
}

// handleNetworkImportKey makes this node a co-owner by importing the key
// (encrypted_privkey/salt from ExportKey's export, plus the passphrase used
// to create it). localOnly.
func (s *Server) handleNetworkImportKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EncryptedPrivkey string         `json:"encrypted_privkey"`
		Passphrase       string         `json:"passphrase"`
		Salt             string         `json:"salt"`
		Name             string         `json:"name"`
		Roster           map[string]any `json:"roster"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.EncryptedPrivkey == "" || body.Salt == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "encrypted_privkey and salt are required"})
		return
	}
	address, key, err := s.selfIdentity()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Could not read node identity: " + err.Error()})
		return
	}
	name := body.Name
	if name == "" {
		name = "admin"
	}
	if _, err := network.ImportKey(s.cfg.NetworkStateFile, body.EncryptedPrivkey, body.Passphrase, body.Salt, name, address, key, body.Roster); err != nil {
		netError(w, err)
		return
	}
	s.netStatusJSON(w, http.StatusCreated)
}

// handleNetworkLeave leaves the network and tears down enforcement. requireAdmin.
func (s *Server) handleNetworkLeave(w http.ResponseWriter, r *http.Request) {
	firewall.Clear() // best-effort
	res, err := network.Leave(s.cfg.NetworkStateFile)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// applyPrivateMode sets/clears AllowedPublicKeys (and drops public Peers) in the
// Yggdrasil config. Takes effect on node restart. Goes through yggconf.Update
// so this read-modify-write can't race a concurrent PersistPeer (peer add/
// remove) clobbering each other's change to the same file.
func (s *Server) applyPrivateMode(enabled bool, memberKeys []string) bool {
	err := yggconf.Update(s.cfg.YggdrasilConfig, func(cfg map[string]any) error {
		if enabled {
			keys := make([]any, len(memberKeys))
			for i, k := range memberKeys {
				keys[i] = k
			}
			cfg["AllowedPublicKeys"] = keys
			cfg["Peers"] = []any{}
		} else {
			cfg["AllowedPublicKeys"] = []any{}
		}
		return nil
	})
	return err == nil
}
