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
	"path/filepath"
	"sync"
)

// mu serializes read-modify-write access to the yggdrasil config file across
// every mutating entry point below (PersistPeer, Update). Without it, e.g. a
// concurrent peer add and a private-mode toggle can each read the same
// pre-mutation document and one's write silently clobbers the other's.
var mu sync.Mutex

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
// file is created with a unique name (not a predictable "path.tmp") so a
// symlink pre-planted at a guessable temp path can't redirect the write, and
// it's created 0600 (the config holds PrivateKey) and renamed into place, so
// a reader never sees a half-written file. HTML escaping is disabled so peer
// URIs and keys are written verbatim, matching Python's json.dump output.
//
// Write takes mu for the duration of the write. It previously did not, and
// documented that callers "must hold it themselves" — which no caller outside
// this package can do, since mu is unexported. That left an exported entry
// point able to clobber a concurrent Update/PersistPeer on the file holding
// PrivateKey, with no way to synchronize. Callers already holding mu use the
// unlocked write() below.
//
// Note this makes Write atomic *as a write*, not as a read-modify-write: if you
// need to load, mutate and store as one unit, use Update.
func Write(path string, cfg map[string]any) error {
	mu.Lock()
	defer mu.Unlock()
	return write(path, cfg)
}

func write(path string, cfg map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	// Encoder.Encode appends a trailing newline; Python's json.dump does not.
	out := bytes.TrimRight(buf.Bytes(), "\n")

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Update loads the config, lets fn mutate it in place, and writes it back —
// all under the same lock PersistPeer uses, so the two mutation entry points
// into this file can never race each other. Mirrors PersistPeer's existing
// contract: a missing config file is a failure (fn is never called), not
// silently treated as an empty document to build from scratch. fn returning
// an error aborts before writing.
func Update(path string, fn func(cfg map[string]any) error) error {
	mu.Lock()
	defer mu.Unlock()

	cfg, err := Read(path)
	if err != nil {
		return err
	}
	if cfg == nil {
		return fs.ErrNotExist
	}
	if err := fn(cfg); err != nil {
		return err
	}
	return write(path, cfg) // already holding mu
}

// PersistPeer adds or removes a peer URI in the on-disk config so it survives a
// node restart. Best-effort, mirroring the Python persist_peer: it returns true
// only when the config was actually read AND changed AND written. An unreadable
// config, or a no-op change, returns false (never an error) — the authoritative
// runtime change has already happened over the admin socket.
func PersistPeer(path, uri string, add bool) bool {
	mu.Lock()
	defer mu.Unlock()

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
	return write(path, cfg) == nil // already holding mu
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
