package exthost

import (
	"context"
	"database/sql"

	"github.com/shod/memortex/internal/store"
)

// Tracks returns the migration tracks of the enabled modules as store tracks,
// in the order of the build. A module with no track gives none.
//
// @created-by T016
// @modified-by T019
// @spec FR-026b
func (h *Host) Tracks() ([]store.ModuleTrack, error) {
	var out []store.ModuleTrack
	for _, it := range h.modules {
		if it.Migrations == nil {
			continue
		}
		m := it.Migrations
		steps, err := store.LoadModuleSteps(m.FS, m.Dir)
		if err != nil {
			return nil, &StartError{Module: it.Module, Step: "migration files"}
		}
		t := store.ModuleTrack{Name: it.Module, Steps: steps, Tables: m.Tables}
		if m.Adopt != nil {
			adopt := m.Adopt
			t.Adopt = func(ctx context.Context, tx *sql.Tx) (int, error) { return adopt(ctx, tx) }
		}
		out = append(out, t)
	}
	return out, nil
}
