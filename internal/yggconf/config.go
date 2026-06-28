// Package yggconf reads and writes the Yggdrasil JSON config the way the Python
// backend does: parse the whole document into a generic map (so every field —
// crucially PrivateKey — round-trips untouched), and write it back atomically.
package yggconf

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
)

// Read parses the config at path into a generic map. A missing file yields
// (nil, nil) — mirroring the Python read_yggdrasil_config() returning None
// without raising. A malformed file yields (nil, err).
func Read(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Write serializes cfg as indented JSON and replaces path atomically. The temp
// file is written 0600 (the config holds PrivateKey) and renamed into place, so
// a reader never sees a half-written file. HTML escaping is disabled so peer
// URIs and keys are written verbatim, matching Python's json.dump output.
func Write(path string, cfg map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	// Encoder.Encode appends a trailing newline; Python's json.dump does not.
	out := bytes.TrimRight(buf.Bytes(), "\n")

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// PersistPeer adds or removes a peer URI in the on-disk config so it survives a
// node restart. Best-effort, mirroring the Python persist_peer: it returns true
// only when the config was actually read AND changed AND written. An unreadable
// config, or a no-op change, returns false (never an error) — the authoritative
// runtime change has already happened over the admin socket.
func PersistPeer(path, uri string, add bool) bool {
	cfg, err := Read(path)
	if err != nil || cfg == nil {
		return false
	}

	peers := toStringSlice(cfg["Peers"])
	changed := false
	if add {
		if !contains(peers, uri) {
			peers = append(peers, uri)
			changed = true
		}
	} else if contains(peers, uri) {
		peers = without(peers, uri)
		changed = true
	}
	if !changed {
		return false
	}

	cfg["Peers"] = peers
	return Write(path, cfg) == nil
}

// toStringSlice coerces a config "Peers" value (decoded from JSON as []any, or
// absent as nil) into []string, dropping any non-string entries.
func toStringSlice(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, e := range raw {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, e := range xs {
		if e == x {
			return true
		}
	}
	return false
}

func without(xs []string, x string) []string {
	out := make([]string, 0, len(xs))
	for _, e := range xs {
		if e != x {
			out = append(out, e)
		}
	}
	return out
}
