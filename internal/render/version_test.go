package render

import (
	"regexp"
	"testing"
)

// The version is 8 hex characters by contract: it is spliced into weak ETags
// (W/"h-<ver>-...") and must stay a valid, short validator component.
func TestVersionIsEightHexChars(t *testing.T) {
	v := Version()
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(v) {
		t.Fatalf("Version() = %q, want 8 hex characters", v)
	}
	if v != Version() {
		t.Fatal("Version() is not stable across calls")
	}
}
