package version

import "testing"

func TestString(t *testing.T) {
	Version, Commit, BuildDate = "1.2.3", "abc123", "2026-11-04T10:00:00Z"
	t.Cleanup(func() { Version, Commit, BuildDate = "dev", "none", "unknown" })

	want := "memortex 1.2.3 (abc123, 2026-11-04T10:00:00Z)"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestStringDefaults(t *testing.T) {
	want := "memortex dev (none, unknown)"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
