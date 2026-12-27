package exthost

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
)

// CommandDeps are the parts of the CLI process that a module command sees through
// ext.CommandContext. The app fills them.
//
// @created-by T022
type CommandDeps struct {
	// Stdout and Stderr are the streams of the command.
	Stdout, Stderr io.Writer
	// Store opens the read-only store on the first call and returns the same store later.
	// The store opens only when the command reads, so a command that writes through the daemon
	// needs no database file.
	Store func(ctx context.Context) (*store.Store, error)
	// ResolveScope applies the client scope ceiling (the core rule). Its errors pass to the
	// command unchanged.
	ResolveScope func(ctx context.Context, requested string) (ext.ScopeDecision, error)
	// Daemon returns the API client of the running daemon.
	Daemon func() *apiclient.Client
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

// commandContext is the ext.CommandContext of one module.
type commandContext struct {
	item ext.RegistryItems
	cfg  ext.Config
	h    *Host
	deps CommandDeps
}

// CommandContext returns the ext.CommandContext of the enabled module `module` for one command
// run. The second case is a module that is not enabled. The database opens on the first read:
// Read returns ErrStartDaemonFirst while a migration track of the module is not at its last
// step.
//
// @created-by T022
// @spec FR-007
func (h *Host) CommandContext(module string, deps CommandDeps) (ext.CommandContext, error) {
	for _, it := range h.modules {
		if it.Module != module {
			continue
		}
		if deps.Now == nil {
			deps.Now = time.Now
		}
		return &commandContext{item: it, cfg: h.configs[module], h: h, deps: deps}, nil
	}
	return nil, fmt.Errorf("exthost: module %q is not enabled", module)
}

// Stdout returns the standard output of the command.
func (c *commandContext) Stdout() io.Writer { return c.deps.Stdout }

// Stderr returns the error output of the command.
func (c *commandContext) Stderr() io.Writer { return c.deps.Stderr }

// Read runs fn with the read-only query handle of the CLI process.
func (c *commandContext) Read(ctx context.Context, fn func(q ext.Queryer) error) error {
	st, err := c.deps.Store(ctx)
	if err != nil {
		return err
	}
	if err := c.h.checkTrack(ctx, c.item, st); err != nil {
		return err
	}
	return fn(st.Reader())
}

// Cards returns the card reader. It opens the store on the first call of a method. Like the
// core CLI read commands, it applies the scope rule of the core: the CLI profile reads every
// scope, and a team-only instance with no valid allowlist reads no card (fail closed).
func (c *commandContext) Cards() ext.CardReader {
	return scopedCards{open: c.deps.Store, resolve: c.deps.ResolveScope}
}

// ResolveScope applies the client scope ceiling to the requested scope.
func (c *commandContext) ResolveScope(ctx context.Context, requested string) (ext.ScopeDecision, error) {
	return c.deps.ResolveScope(ctx, requested)
}

// Daemon returns the API client of the daemon.
func (c *commandContext) Daemon() *apiclient.Client { return c.deps.Daemon() }

// Now returns the time of the clock.
func (c *commandContext) Now() time.Time { return c.deps.Now() }

// Config returns the config of the module.
func (c *commandContext) Config() ext.Config { return c.cfg }
