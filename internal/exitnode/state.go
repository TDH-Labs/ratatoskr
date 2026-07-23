package exitnode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// ReadState reads the shared commander-state.json, returning {} on any error
// (the file is a convenience; live rules are the source of truth).
func ReadState(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var s map[string]any
	if err := json.Unmarshal(data, &s); err != nil {
		return map[string]any{}
	}
	return s
}

// stateMu serializes WriteState's read-merge-write. The merge preserves other
// keys only if nothing else mutates the file in between: two concurrent admin
// requests (say POST /api/exit-node and POST /api/client-exit) would otherwise
// each read the same pre-mutation document and the later rename would silently
// drop the earlier writer's key. The atomic rename prevents a torn file, not a
// lost update. yggconf already serializes its equivalent path; these state
// files had been left without it.
var stateMu sync.Mutex

// WriteState merges updates into the existing state, preserving other keys
// (e.g. the client-exit module's keys), and writes it back. Best-effort: a
// write failure is swallowed, matching the Python _write_state.
func WriteState(path string, updates map[string]any) {
	stateMu.Lock()
	defer stateMu.Unlock()

	s := ReadState(path)
	for k, v := range updates {
		s[k] = v
	}
	data, err := json.Marshal(s)
	if err != nil {
		return
	}
	// A unique temp name (not a predictable "path.tmp") so a pre-planted
	// symlink can't redirect the write; os.CreateTemp's 0600 also fixes this
	// file's previous world-readable 0644 to match this codebase's other
	// state files.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(name)
		return
	}
	os.Rename(name, path)
}

func savedExitIntent(path string) bool {
	return boolOr(ReadState(path)["exit_node"], false)
}

// savedSources returns the exit_sources recorded at enable time, or the mesh
// default. Used by disable/status so they act on exactly what enable installed.
func savedSources(path string) []string {
	raw, ok := ReadState(path)["exit_sources"].([]any)
	if !ok || len(raw) == 0 {
		return []string{YggPrefix}
	}
	out := make([]string, 0, len(raw))
	for _, e := range raw {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{YggPrefix}
	}
	return out
}

func savedClientState(path string) map[string]any {
	if m, ok := ReadState(path)["client_exit"].(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func boolOr(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func strOr(v any, def string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return def
}

func toAnySlice(xs []string) []any {
	out := make([]any, len(xs))
	for i, s := range xs {
		out[i] = s
	}
	return out
}
