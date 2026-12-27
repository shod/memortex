package exthost

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
)

// ErrStartDaemonFirst is the fixed error of a tool call while a migration track of the module
// is not at its last step. The mcp process reads the database only, so the daemon has to run
// the missing steps first.
//
// @created-by T020
// @spec FR-026b
var ErrStartDaemonFirst = errors.New("start the daemon first")

// ToolDeps are the parts of the mcp process that a module tool sees through ext.ToolContext.
// The app fills them.
//
// @created-by T020
type ToolDeps struct {
	// Store is the read-only store of the mcp process.
	Store *store.Store
	// ResolveScope applies the client scope ceiling (the core rule). Its errors pass to the
	// tool unchanged, so the core text stays.
	ResolveScope func(ctx context.Context, requested string) (ext.ScopeDecision, error)
	// Daemon returns the API client of the running daemon.
	Daemon func() *apiclient.Client
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

// toolContext is the ext.ToolContext of one module.
type toolContext struct {
	cfg  ext.Config
	deps ToolDeps
}

// ToolContext returns the ext.ToolContext of the enabled module `module` for one tool call. It
// returns ErrStartDaemonFirst when the migration track of the module in the database is not at
// its last step. The second case is a module that is not enabled.
//
// @created-by T020
// @spec FR-026b
func (h *Host) ToolContext(ctx context.Context, module string, deps ToolDeps) (ext.ToolContext, error) {
	for _, it := range h.modules {
		if it.Module != module {
			continue
		}
		if err := h.checkTrack(ctx, it, deps.Store); err != nil {
			return nil, err
		}
		if deps.Now == nil {
			deps.Now = time.Now
		}
		return &toolContext{cfg: h.configs[module], deps: deps}, nil
	}
	return nil, fmt.Errorf("exthost: module %q is not enabled", module)
}

// checkTrack compares the applied version of the track of a module with its number of steps.
func (h *Host) checkTrack(ctx context.Context, it ext.RegistryItems, st *store.Store) error {
	if it.Migrations == nil {
		return nil
	}
	m := it.Migrations
	steps, err := store.LoadModuleSteps(m.FS, m.Dir)
	if err != nil {
		return &StartError{Module: it.Module, Step: "migration files"}
	}
	v, err := st.ModuleTrackVersion(ctx, it.Module)
	if err != nil {
		return err
	}
	if v < len(steps) {
		return ErrStartDaemonFirst
	}
	return nil
}

// Read runs fn with the read-only query handle of the mcp process.
func (c *toolContext) Read(_ context.Context, fn func(q ext.Queryer) error) error {
	return fn(c.deps.Store.Reader())
}

// Cards returns the card reader. It returns only the cards inside the ceiling of the client
// profile; when the scope cannot be resolved it returns an error and no card (fail closed).
func (c *toolContext) Cards() ext.CardReader {
	return scopedCards{
		open:    func(context.Context) (*store.Store, error) { return c.deps.Store, nil },
		resolve: c.deps.ResolveScope,
	}
}

// ResolveScope applies the client scope ceiling to the requested scope.
func (c *toolContext) ResolveScope(ctx context.Context, requested string) (ext.ScopeDecision, error) {
	return c.deps.ResolveScope(ctx, requested)
}

// Daemon returns the API client of the daemon.
func (c *toolContext) Daemon() *apiclient.Client { return c.deps.Daemon() }

// Now returns the time of the clock.
func (c *toolContext) Now() time.Time { return c.deps.Now() }

// Config returns the config of the module.
func (c *toolContext) Config() ext.Config { return c.cfg }
