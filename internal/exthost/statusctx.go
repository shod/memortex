package exthost

import (
	"context"
	"encoding/json"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// ModuleStatus is the status output of the modules.
//
// @created-by T029
type ModuleStatus struct {
	// Lines are the lines for the text of `memortex status`, in module order.
	Lines []string
	// JSON holds modules.<name>. A module whose status function failed has no entry.
	JSON map[string]json.RawMessage
}

// statusContext is the ext.StatusContext of one module over a read-only store.
//
// @created-by T029
type statusContext struct {
	st  *store.Store
	now func() time.Time
	cfg ext.Config
}

// Read runs fn with the read-only query handle.
func (c *statusContext) Read(_ context.Context, fn func(q ext.Queryer) error) error {
	return fn(c.st.Reader())
}

// Now returns the time of the clock.
func (c *statusContext) Now() time.Time { return c.now() }

// Config returns the config of the module.
func (c *statusContext) Config() ext.Config { return c.cfg }

// StatusFailedText is the fixed line of a module whose status function failed.
//
// @created-by T029
func StatusFailedText(module string) string { return module + ": status not available" }

// ModuleStatus runs the status functions of the enabled modules over the read-only store st.
// An error or a panic of a function, and a migration track that is not at its last step, give
// the fixed line and no JSON block. The text of the error is not kept.
//
// @created-by T029
// @spec FR-008
func (h *Host) ModuleStatus(ctx context.Context, st *store.Store, now func() time.Time) ModuleStatus {
	var out ModuleStatus
	if h == nil {
		return out
	}
	if now == nil {
		now = time.Now
	}
	for _, it := range h.modules {
		if it.Status == nil {
			continue
		}
		c := &statusContext{st: st, now: now, cfg: h.configs[it.Module]}
		lines, raw, ok := h.runStatus(ctx, it, c)
		if !ok {
			out.Lines = append(out.Lines, StatusFailedText(it.Module))
			continue
		}
		out.Lines = append(out.Lines, lines...)
		if raw != nil {
			if out.JSON == nil {
				out.JSON = map[string]json.RawMessage{}
			}
			out.JSON[it.Module] = raw
		}
	}
	return out
}

// runStatus runs both functions of one module. It returns false on any failure.
func (h *Host) runStatus(ctx context.Context, it ext.RegistryItems, c *statusContext) (lines []string, raw json.RawMessage, ok bool) {
	defer func() {
		// The panic value may hold collected text, so it is dropped.
		if recover() != nil {
			lines, raw, ok = nil, nil, false
		}
	}()
	if h.checkTrack(ctx, it, c.st) != nil {
		return nil, nil, false
	}
	if it.Status.Lines != nil {
		l, err := it.Status.Lines(ctx, c)
		if err != nil {
			return nil, nil, false
		}
		lines = l
	}
	if it.Status.JSON != nil {
		v, err := it.Status.JSON(ctx, c)
		if err != nil {
			return nil, nil, false
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, nil, false
		}
		raw = b
	}
	return lines, raw, true
}
