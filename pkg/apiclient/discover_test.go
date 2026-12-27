package apiclient

import (
	"errors"
	"testing"
)

// TestDiscoverMissingRunFileIsNotRunning checks that a missing run file gives
// ErrNotRunning, also when Getenv is nil (the process environment is used).
//
// @created-by T036
// @spec FR-005
func TestDiscoverMissingRunFileIsNotRunning(t *testing.T) {
	l := newLayout(t, testToken(8), "")

	for name, getenv := range map[string]func(string) string{
		"fake env": noEnv,
		"nil env":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Discover(l.options(getenv))
			if !errors.Is(err, ErrNotRunning) {
				t.Fatalf("err = %v, want ErrNotRunning", err)
			}
		})
	}
}
