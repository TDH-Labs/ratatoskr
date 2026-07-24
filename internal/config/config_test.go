package config

import "testing"

// TestLoadDefaults pins the two defaults a pen-test remediation pass changed
// deliberately: CORS is same-origin-only unless explicitly opted into
// wildcard, while ListenAddr stays all-interfaces (the real fix for the
// unauthenticated-endpoint exposure is requireAdmin gating, not a loopback
// bind that would break remote mesh-admin access).
func TestLoadDefaults(t *testing.T) {
	cfg := Load()
	if cfg.CORSOrigins != "" {
		t.Errorf("default CORSOrigins = %q, want \"\" (same-origin only)", cfg.CORSOrigins)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("default ListenAddr = %q, want \":8080\"", cfg.ListenAddr)
	}
}
