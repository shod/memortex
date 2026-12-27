package app

import (
	"os"
	"testing"
)

// TestMain makes every test of this package safe from paid LLM calls. After
// T026 a daemon started without runHooks.provider builds the real claude-cli
// provider. Pointing claudeCommand at a command that does not exist makes that
// provider report "not ready", so the daemon runs without the carder and never
// runs claude. A test that needs a carder sets runHooks.provider itself.
//
// @created-by T027
// @spec FR-001
func TestMain(m *testing.M) {
	claudeCommand = "brain-test-no-such-claude-command"
	os.Exit(m.Run())
}
