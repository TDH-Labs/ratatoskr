// Package admins implements remote-admin device tokens: a paired device (e.g. a
// phone) may drive management endpoints over the mesh under two factors enforced
// together — its Yggdrasil source address (self-certifying, unspoofable over TCP)
// bound to an admin record, plus a high-entropy bearer token stored only as a
// salted SHA-256. Enrollment/revocation are loopback-only (gated by the caller).
// Reimplements the remote-admin tokens from the original Python backend.
package admins

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// stateMu serializes read-modify-write access to the admin state file across
// AddDevice, RevokeDevice, and Verify. Without it, concurrent requests can
// each read the same pre-claim state and independently "win" claim-on-first-use
// binding from different source addresses before either write lands — see
// TestClaimOnFirstUseRace.
var stateMu sync.Mutex

const (
	TokenPrefix    = "rk_" // aids secret-scanning / gitignore
	tokenBytes     = 32    // 256-bit tokens
	DefaultTTLDays = 90    // 0 disables expiry
	claimWindow    = 10 * time.Minute
)

// AdminError is a user-facing admin error (returned verbatim in HTTP).
type AdminError struct{ Msg string }

func (e *AdminError) Error() string { return e.Msg }

func nowUTC() time.Time { return time.Now().UTC() }

func iso(t time.Time) string { return t.Format("2006-01-02T15:04:05-07:00") }

func parseISO(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// normAddr returns the canonical (compressed) IPv6 form, or "" if not an address.
func normAddr(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To16() == nil || ip.To4() != nil {
		return ""
	}
	return ip.String()
}

// --- persistence (atomic, 0600 — these are credentials) ---

func LoadState(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{"admins": []any{}}
	}
	var s map[string]any
	if err := json.Unmarshal(data, &s); err != nil {
		return map[string]any{"admins": []any{}}
	}
	if _, ok := s["admins"].([]any); !ok {
		s["admins"] = []any{}
	}
	return s
}

func SaveState(path string, state map[string]any) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return &AdminError{"Could not write admin state: " + err.Error()}
	}
	// A unique temp name (not a predictable "path.tmp") so a pre-planted
	// symlink can't redirect the write.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return &AdminError{"Could not write admin state: " + err.Error()}
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil {
		os.Remove(name)
		return &AdminError{"Could not write admin state: " + werr.Error()}
	}
	if cerr != nil {
		os.Remove(name)
		return &AdminError{"Could not write admin state: " + cerr.Error()}
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return &AdminError{"Could not write admin state: " + err.Error()}
	}
	return nil
}

// Hash returns the salted SHA-256 of token (hex). Tokens are 256-bit random, so
// a fast salted hash is sufficient — there is no low-entropy secret to brute.
func Hash(token, salt string) string {
	saltBytes, _ := hex.DecodeString(salt)
	h := sha256.Sum256(append(saltBytes, []byte(token)...))
	return hex.EncodeToString(h[:])
}

// randRead is indirected (rather than called directly as crypto/rand.Read)
// so an entropy-source failure is actually testable; see admins_test.go.
var randRead = rand.Read

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := randRead(b); err != nil {
		return "", &AdminError{"Could not generate secure random bytes: " + err.Error()}
	}
	return hex.EncodeToString(b), nil
}

func adminList(state map[string]any) []any {
	l, _ := state["admins"].([]any)
	return l
}

func rstr(rec map[string]any, k string) string {
	s, _ := rec[k].(string)
	return s
}

// PublicRecord is a record without the hash/salt — safe to return over the API.
func PublicRecord(rec map[string]any) map[string]any {
	var bound any = rec["bound_address"]
	claimed := false
	if s, ok := bound.(string); ok && s != "" {
		claimed = true
	} else {
		bound = nil
	}
	return map[string]any{
		"id":            rec["id"],
		"name":          rec["name"],
		"bound_address": bound,
		"claimed":       claimed,
		"created":       rec["created"],
		"last_seen":     rec["last_seen"],
		"expires":       rec["expires"],
	}
}

// AddDevice creates an admin device, returning its public record and the
// plaintext token (returned exactly once, never stored in the clear). An empty
// boundAddress means claim-on-first-use within the claim window.
func AddDevice(path, name, boundAddress string, ttlDays int) (map[string]any, string, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	var bound any = nil
	if boundAddress != "" {
		n := normAddr(boundAddress)
		if n == "" {
			return nil, "", &AdminError{"bound address must be a valid IPv6 (Yggdrasil) address"}
		}
		bound = n
	}

	state := LoadState(path)
	raw := make([]byte, tokenBytes)
	if _, err := randRead(raw); err != nil {
		return nil, "", &AdminError{"Could not generate secure random bytes: " + err.Error()}
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	salt, err := randHex(16)
	if err != nil {
		return nil, "", err
	}
	now := nowUTC()

	name = strings.TrimSpace(name)
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" {
		name = "device"
	}

	var expires any = nil
	if ttlDays != 0 {
		expires = iso(now.AddDate(0, 0, ttlDays))
	}
	var claimDeadline any = nil
	if bound == nil {
		claimDeadline = iso(now.Add(claimWindow))
	}

	id, err := randHex(4)
	if err != nil {
		return nil, "", err
	}
	rec := map[string]any{
		"id":             id,
		"name":           name,
		"bound_address":  bound,
		"token_sha256":   Hash(token, salt),
		"salt":           salt,
		"created":        iso(now),
		"last_seen":      nil,
		"expires":        expires,
		"claim_deadline": claimDeadline,
	}
	state["admins"] = append(adminList(state), rec)
	if err := SaveState(path, state); err != nil {
		return nil, "", err
	}
	return PublicRecord(rec), token, nil
}

// ListDevices returns the non-sensitive list of admin devices.
func ListDevices(path string) []any {
	out := []any{}
	for _, r := range adminList(LoadState(path)) {
		if rec, ok := r.(map[string]any); ok {
			out = append(out, PublicRecord(rec))
		}
	}
	return out
}

// RevokeDevice removes an admin device by id. Immediate and local.
func RevokeDevice(path, deviceID string) (bool, error) {
	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	admins := adminList(state)
	remaining := make([]any, 0, len(admins))
	for _, r := range admins {
		if rec, ok := r.(map[string]any); ok && rstr(rec, "id") != deviceID {
			remaining = append(remaining, r)
		}
	}
	if len(remaining) == len(admins) {
		return false, nil
	}
	state["admins"] = remaining
	if err := SaveState(path, state); err != nil {
		return false, err
	}
	return true, nil
}

func expired(rec map[string]any, now time.Time) bool {
	exp, ok := parseISO(rstr(rec, "expires"))
	return ok && !now.Before(exp)
}

// Verify returns the matched record's public view if token is valid from
// sourceAddress, else nil. Constant-time comparison, expiry enforcement, and
// claim-on-first-use binding to sourceAddress on first successful use.
func Verify(path, token, sourceAddress string) map[string]any {
	if token == "" || sourceAddress == "" {
		return nil
	}
	source := normAddr(sourceAddress)
	if source == "" {
		return nil
	}

	stateMu.Lock()
	defer stateMu.Unlock()

	state := LoadState(path)
	now := nowUTC()
	for _, r := range adminList(state) {
		rec, ok := r.(map[string]any)
		if !ok {
			continue
		}
		candidate := Hash(token, rstr(rec, "salt"))
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(rstr(rec, "token_sha256"))) != 1 {
			continue
		}
		// Token matches this record; apply policy.
		if expired(rec, now) {
			return nil
		}
		bound, hasBound := rec["bound_address"].(string)
		if !hasBound || bound == "" {
			// Claim-on-first-use: must be inside the window, then pin forever.
			deadline, ok := parseISO(rstr(rec, "claim_deadline"))
			if !ok || now.After(deadline) {
				return nil
			}
			rec["bound_address"] = source
			rec["claim_deadline"] = nil
		} else if bound != source {
			return nil
		}
		rec["last_seen"] = iso(now)
		SaveState(path, state)
		return PublicRecord(rec)
	}
	return nil
}

// Audit appends a JSON line recording an admin action. Best-effort; never errors.
func Audit(auditPath, action, source string, device any) {
	line, err := json.Marshal(map[string]any{
		"ts":     iso(nowUTC()),
		"action": action,
		"source": source,
		"device": device,
	})
	if err != nil {
		return
	}
	f, err := os.OpenFile(auditPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}
