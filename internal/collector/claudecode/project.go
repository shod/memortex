package claudecode

import (
	"context"
	"fmt"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// resolveProject returns the ID of the project for a session folder, creating
// it on the first sight of its slug. It returns nil, nil when the folder gives
// no project (research R2, R3).
//
// @created-by T006
// @modified-by T007
// @spec FR-001
func (c *Collector) resolveProject(ctx context.Context, run *runState, cwd string) (*int64, error) {
	redacted := redact.Default().Redact(cwd).Text
	rules := c.opts.ProjectRules
	if rules.Home == "" {
		rules.Home = c.opts.Getenv("USERPROFILE")
		if rules.Home == "" {
			rules.Home = c.opts.Getenv("HOME")
		}
	}
	ref, ok := store.ProjectFromCwd(redacted, rules)
	if !ok {
		return nil, nil
	}
	slug := ref.Slug
	if id, found := run.slugs[slug]; found {
		return &id, nil
	}
	id, err := c.opts.Store.EnsureProject(ctx, store.Project{Slug: slug, Name: ref.Name, LocalPath: ref.Path})
	if err != nil {
		return nil, fmt.Errorf("claudecode: ensure project %q: %w", slug, err)
	}
	run.slugs[slug] = id
	return &id, nil
}
