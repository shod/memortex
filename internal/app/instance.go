package app

import (
	"fmt"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// loadInstance loads (or creates) the instance identity in cfg.DataDir with the
// configured instance name. It returns the identity and the store option that
// gives every new card its origin and uid.
//
// @created-by T009
// @modified-by T032
// @spec FR-004
func loadInstance(cfg config.Config) (brainsync.Instance, store.Option, error) {
	inst, err := brainsync.LoadOrCreateInstance(cfg.DataDir, cfg.InstanceName)
	if err != nil {
		return brainsync.Instance{}, nil, fmt.Errorf("load instance: %w", err)
	}
	return inst, store.WithInstance(inst.ID, brainsync.NewULIDNow), nil
}

// readOnlyInstanceOpts returns the store options for a read-only open: the
// instance id, so own cards are told from foreign cards. It never creates
// instance.json. A missing or bad file gives no option, and the store then has
// no identity (it does not guard and does not mark origins).
//
// @created-by phase-4-review
// @spec FR-017
func readOnlyInstanceOpts(cfg config.Config) []store.Option {
	inst, err := brainsync.LoadInstance(cfg.DataDir, cfg.InstanceName)
	if err != nil {
		return nil
	}
	return []store.Option{store.WithInstance(inst.ID, brainsync.NewULIDNow)}
}
