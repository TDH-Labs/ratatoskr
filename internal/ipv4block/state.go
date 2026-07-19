package ipv4block

import (
	"encoding/json"
	"os"
)

// readState/writeState are a local copy of internal/exitnode's ReadState/
// WriteState (same file, same atomic-merge semantics) — duplicated rather
// than imported to avoid an import cycle (exitnode now depends on ipv4block
// for its lifecycle hooks, so ipv4block cannot depend back on exitnode).
// Matches this codebase's existing precedent of small helper duplication
// across sibling packages (e.g. IfName() is independently defined in both
// firewall.go and exitnode.go).
func readState(path string) map[string]any {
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

func writeState(path string, updates map[string]any) {
	s := readState(path)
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
