package exthost

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// errScopeHookPanic is the error that a panic of a scope hook becomes. It holds no panic text.
var errScopeHookPanic = errors.New("exthost: a scope hook panicked")

// ScopeHook returns the hook that calls OnScopeApply of each enabled module inside the open
// scope transaction, after the core item, segment and card steps (the hook sees the new card
// scope; the core steps run again after it). It returns nil when no module has an OnScopeApply hook. A hook error stops
// the chain and is returned, so the core rolls the whole scope change back. A panic of a hook is
// recovered and treated as an error; the log has one fixed line with the module name and the
// panic value stays out of it.
//
// @created-by T028
// @spec FR-026b
func (h *Host) ScopeHook(deps DaemonDeps) store.ScopeHook {
	if h == nil {
		return nil
	}
	log := deps.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var mods []ext.RegistryItems
	for _, it := range h.modules {
		if len(it.OnScopeApply) > 0 {
			mods = append(mods, it)
		}
	}
	if len(mods) == 0 {
		return nil
	}
	return func(ctx context.Context, tx *sql.Tx, itemIDs []int64) error {
		for _, it := range mods {
			d := &moduleDaemon{module: it.Module, items: it, cfg: h.configs[it.Module], deps: deps}
			view := &txAdapter{d: d, tx: tx}
			for _, fn := range it.OnScopeApply {
				if err := callScopeHook(ctx, log, it.Module, view, itemIDs, fn); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// callScopeHook runs one hook with a copy of the item ids and turns a panic into an error.
func callScopeHook(ctx context.Context, log *slog.Logger, module string, tx ext.Tx, itemIDs []int64,
	fn func(context.Context, ext.Tx, ext.ScopeChange) error,
) (err error) {
	defer func() {
		if recover() != nil {
			log.ErrorContext(ctx, "module hook panicked", "module", module, "hook", "OnScopeApply")
			err = errScopeHookPanic
		}
	}()
	if err := fn(ctx, tx, ext.ScopeChange{ItemIDs: append([]int64(nil), itemIDs...)}); err != nil {
		return fmt.Errorf("exthost: scope hook of module %q: %w", module, err)
	}
	return nil
}
