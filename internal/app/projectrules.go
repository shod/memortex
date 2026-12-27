package app

import (
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// projectRules builds the project rules for the collector and for the backfill.
// Both callers use this one function, so they always agree on the rules.
// It sets Home (an empty home means no folder is treated as home) and the
// configured worktree roots. Each root is redacted once, so a root matches the
// already redacted cwd the same way (research R5).
//
// @created-by T003
// @modified-by T011
// @spec FR-009
func projectRules(cfg config.Config, home string) store.ProjectRules {
	rules := store.ProjectRules{Home: home}
	if len(cfg.WorktreeRoots) > 0 {
		r := redact.Default()
		rules.WorktreeRoots = make([]string, 0, len(cfg.WorktreeRoots))
		for _, root := range cfg.WorktreeRoots {
			rules.WorktreeRoots = append(rules.WorktreeRoots, r.Redact(root).Text)
		}
	}
	return rules
}
