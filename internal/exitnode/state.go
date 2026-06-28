package exitnode

import (
	"encoding/json"
	"os"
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

// WriteState merges updates into the existing state, preserving other keys
// (e.g. the client-exit module's keys), and writes it back. Best-effort: a
// write failure is swallowed, matching the Python _write_state.
func WriteState(path string, updates map[string]any) {
	s := ReadState(path)
	for k, v := range updates {
		s[k] = v
	}
	data, err := json.Marshal(s)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) != nil {
		return
	}
	os.Rename(tmp, path)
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
